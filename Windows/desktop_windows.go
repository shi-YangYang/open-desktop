package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf16"
	"unsafe"
)

var user = syscall.NewLazyDLL("user32.dll")
var gdi = syscall.NewLazyDLL("gdi32.dll")
var metric = user.NewProc("GetSystemMetrics")
var foreground = user.NewProc("GetForegroundWindow")
var sendInput = user.NewProc("SendInput")

type winDesktop struct {
	dragMu         sync.Mutex
	dragTimer      *time.Timer
	dragGeneration uint64
	captureSlot    chan struct{}
}

func platformDesktop() desktop {
	if dpi := user.NewProc("SetProcessDpiAwarenessContext"); dpi.Find() == nil {
		dpi.Call(^uintptr(3))
	} else {
		user.NewProc("SetProcessDPIAware").Call()
	}
	return &winDesktop{captureSlot: make(chan struct{}, 1)}
}

func geometry() screenContext {
	w, _, _ := metric.Call(0)
	h, _, _ := metric.Call(1)
	win, _, _ := foreground.Call()
	return screenContext{width: int(w), height: int(h), window: win, at: time.Now()}
}

type rect struct{ left, top, right, bottom int32 }

func titleOf(hwnd uintptr) string {
	buffer := make([]uint16, 512)
	user.NewProc("GetWindowTextW").Call(hwnd, uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
	return syscall.UTF16ToString(buffer)
}
func windowID(hwnd uintptr) string {
	var pid uint32
	user.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return fmt.Sprintf("%d/%x", pid, hwnd)
}
func windowGeometry(hwnd uintptr, id string) (screenContext, error) {
	var r rect
	ok, _, _ := user.NewProc("GetWindowRect").Call(hwnd, uintptr(unsafe.Pointer(&r)))
	visible, _, _ := user.NewProc("IsWindowVisible").Call(hwnd)
	minimized, _, _ := user.NewProc("IsIconic").Call(hwnd)
	if ok == 0 || visible == 0 || minimized != 0 || windowID(hwnd) != id || r.right <= r.left || r.bottom <= r.top {
		return screenContext{}, errors.New("目标窗口已关闭或最小化。请恢复窗口或重新选择。")
	}
	return screenContext{width: int(r.right - r.left), height: int(r.bottom - r.top), left: int(r.left), top: int(r.top), window: hwnd, pinned: id, title: titleOf(hwnd), at: time.Now()}, nil
}

func windowPath(hwnd uintptr) string {
	var pid uint32
	user.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	kernel := syscall.NewLazyDLL("kernel32.dll")
	handle, _, _ := kernel.NewProc("OpenProcess").Call(0x1000, 0, uintptr(pid))
	if handle == 0 {
		return ""
	}
	defer kernel.NewProc("CloseHandle").Call(handle)
	var buf [1024]uint16
	size := uint32(len(buf))
	ok, _, _ := kernel.NewProc("QueryFullProcessImageNameW").Call(handle, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:size])
}

type catalog struct {
	entries []windowTarget
}

func describeWindow(hwnd uintptr) catalogWindow {
	visible, _, _ := user.NewProc("IsWindowVisible").Call(hwnd)
	if visible == 0 {
		return catalogWindow{}
	}
	minimized, _, _ := user.NewProc("IsIconic").Call(hwnd)
	var r rect
	ok, _, _ := user.NewProc("GetWindowRect").Call(hwnd, uintptr(unsafe.Pointer(&r)))
	w := catalogWindow{visible: true, minimized: minimized != 0, bounds: ok != 0 && r.right > r.left && r.bottom > r.top, title: titleOf(hwnd)}
	if strings.TrimSpace(w.title) == "" {
		var class [256]uint16
		user.NewProc("GetClassNameW").Call(hwnd, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
		w.class = syscall.UTF16ToString(class[:])
		w.large = r.right-r.left >= 240 && r.bottom-r.top >= 120
		owner, _, _ := user.NewProc("GetWindow").Call(hwnd, 4) // GW_OWNER
		w.owned = owner != 0
		style, _, _ := user.NewProc("GetWindowLongW").Call(hwnd, 0xfffffff0)
		extended, _, _ := user.NewProc("GetWindowLongW").Call(hwnd, 0xffffffec)
		w.style, w.extended = uint32(style), uint32(extended)
	}
	return w
}

var enumerate = syscall.NewCallback(func(hwnd, param uintptr) uintptr {
	list := (*catalog)(unsafe.Pointer(param))
	w := describeWindow(hwnd)
	if !w.selectable() {
		return 1
	}
	id := windowID(hwnd)
	path := windowPath(hwnd)
	name := "Windows"
	if path != "" {
		base := filepath.Base(path)
		name = strings.TrimSuffix(base, filepath.Ext(base))
	}
	title := strings.TrimSpace(w.title)
	if title == "" {
		if path == "" {
			return 1
		}
		title = name
	} else {
		title = w.title
	}
	outside := false
	list.entries = append(list.entries, windowTarget{Minimized: w.minimized, OutsideCurrentSpace: &outside, ID: id, Title: title, App: name})
	return 1
})

func (*winDesktop) windows() []windowTarget {
	list := catalog{entries: []windowTarget{}}
	user.NewProc("EnumWindows").Call(enumerate, uintptr(unsafe.Pointer(&list)))
	var screens []windowTarget
	for _, m := range monitors() {
		if !m.primary {
			screens = append(screens, m.target())
		}
	}
	return append(screens, list.entries...)
}
func (d *winDesktop) reveal(id string) error {
	_, raw, ok := strings.Cut(id, "/")
	v, err := strconv.ParseUint(raw, 16, 64)
	if !ok || err != nil {
		return errors.New("窗口标识无效。")
	}
	hwnd := uintptr(v)
	w := describeWindow(hwnd)
	if !w.selectable() || windowID(hwnd) != id {
		return errors.New("目标窗口不可用，请刷新窗口列表。")
	}
	if w.minimized {
		// SW_RESTORE only on an explicit selection. Never restore on a poll.
		sent, _, _ := user.NewProc("ShowWindowAsync").Call(hwnd, 9)
		if sent == 0 {
			return errors.New("无法恢复窗口，请在电脑上还原后重试。")
		}
		deadline := time.Now().Add(900 * time.Millisecond)
		for time.Now().Before(deadline) {
			if windowID(hwnd) != id {
				return errors.New("目标窗口已关闭，请刷新窗口列表。")
			}
			if _, err := windowGeometry(hwnd, id); err == nil {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if _, err := windowGeometry(hwnd, id); err != nil {
		return err
	}
	if top, _, _ := foreground.Call(); top != hwnd {
		user.NewProc("SetForegroundWindow").Call(hwnd)
	}
	// Windows can deny foreground activation. The isolated window can still be
	// previewed; clicks and typing independently verify their destination.
	return nil
}
func (d *winDesktop) captureWindow(id string, profile stillProfile) ([]byte, screenContext, string, error) {
	wakeDisplayForView()
	if isDisplay(id) {
		return captureDisplay(id, profile)
	}
	_, raw, ok := strings.Cut(id, "/")
	handle, err := strconv.ParseUint(raw, 16, 64)
	if !ok || err != nil {
		return nil, screenContext{}, "", errors.New("无效窗口")
	}
	ctx, err := windowGeometry(uintptr(handle), id)
	if err != nil {
		return nil, ctx, "", err
	}
	// An unresponsive third-party window may block PrintWindow. Bound workers and
	// release the host request loop even if that application never responds.
	select {
	case d.captureSlot <- struct{}{}:
	default:
		return nil, ctx, "", errors.New("窗口暂未响应，可选择整屏视图。")
	}
	type result struct {
		data  []byte
		frame screenContext
		title string
		err   error
	}
	ch := make(chan result, 1)
	go func() {
		data, frame, title, err := capturePixels(ctx, profile)
		<-d.captureSlot
		ch <- result{data, frame, title, err}
	}()
	select {
	case v := <-ch:
		return v.data, v.frame, v.title, v.err
	case <-time.After(1800 * time.Millisecond):
		return nil, ctx, "", errors.New("窗口绘制超时，可选择整屏视图。")
	}
}

type bitmapHeader struct {
	Size                   uint32
	Width, Height          int32
	Planes, BitCount       uint16
	Compression, SizeImage uint32
	XPels, YPels           int32
	Used, Important        uint32
}

// Only deliver pixels from the ordinary interactive desktop. A failed GDI
// allocation on that desktop is a frame failure, not evidence of a UAC prompt.
func captureDesktopAccess() error {
	desk, _, e := user.NewProc("OpenInputDesktop").Call(0, 0, 1) // DESKTOP_READOBJECTS
	if desk == 0 {
		if e == syscall.Errno(5) {
			return errors.New("无法读取 Windows 桌面，请解锁电脑并退出安全桌面。")
		}
		return errors.New("无法确认当前 Windows 桌面，已暂停捕获。")
	}
	defer user.NewProc("CloseDesktop").Call(desk)
	var name [256]uint16
	var size uint32
	ok, _, _ := user.NewProc("GetUserObjectInformationW").Call(desk, 2, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)*2), uintptr(unsafe.Pointer(&size)))
	if ok == 0 {
		return errors.New("无法确认当前 Windows 桌面，已暂停捕获。")
	}
	if !strings.EqualFold(syscall.UTF16ToString(name[:]), "Default") {
		return errors.New("当前不是默认交互桌面，已暂停捕获。")
	}
	return nil
}

func capturePixels(ctx screenContext, profile stillProfile) ([]byte, screenContext, string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := captureDesktopAccess(); err != nil {
		return nil, ctx, "", err
	}
	fail := errors.New("正在刷新画面。")
	if ctx.width <= 0 || ctx.height <= 0 {
		return nil, ctx, "", fail
	}
	scale := math.Min(1, profile.edge/math.Max(float64(ctx.width), float64(ctx.height)))
	w, h := int(float64(ctx.width)*scale), int(float64(ctx.height)*scale)
	if w < 1 || h < 1 {
		return nil, ctx, "", fail
	}
	dc, _, _ := user.NewProc("GetDC").Call(0)
	if dc == 0 {
		return nil, ctx, "", fail
	}
	defer user.NewProc("ReleaseDC").Call(0, dc)
	source := dc
	if ctx.pinned != "" {
		if int64(ctx.width)*int64(ctx.height) > 32_000_000 {
			return nil, ctx, "", errors.New("窗口尺寸过大。")
		}
		buffer, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
		if buffer == 0 {
			return nil, ctx, "", fail
		}
		defer gdi.NewProc("DeleteDC").Call(buffer)
		full, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, uintptr(ctx.width), uintptr(ctx.height))
		if full == 0 {
			return nil, ctx, "", fail
		}
		defer gdi.NewProc("DeleteObject").Call(full)
		prev, _, _ := gdi.NewProc("SelectObject").Call(buffer, full)
		if prev == 0 || prev == ^uintptr(0) {
			return nil, ctx, "", fail
		}
		defer gdi.NewProc("SelectObject").Call(buffer, prev)
		ok, _, _ := user.NewProc("PrintWindow").Call(ctx.window, buffer, 2)
		if ok == 0 {
			return nil, ctx, "", errors.New("此窗口无法单独捕获，请选择整屏视图。")
		}
		source = buffer
	}
	mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	if mem == 0 {
		return nil, ctx, "", fail
	}
	defer gdi.NewProc("DeleteDC").Call(mem)
	// Draw directly into a top-down 32-bit DIB. The JPEG encoder owns a copy
	// before the bitmap is released. No second driver readback is required.
	header := bitmapHeader{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	var pixels unsafe.Pointer
	bmp, _, _ := gdi.NewProc("CreateDIBSection").Call(dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&pixels)), 0, 0)
	if bmp == 0 {
		return nil, ctx, "", fail
	}
	defer gdi.NewProc("DeleteObject").Call(bmp)
	if pixels == nil {
		return nil, ctx, "", fail
	}
	old, _, _ := gdi.NewProc("SelectObject").Call(mem, bmp)
	if old == 0 || old == ^uintptr(0) {
		return nil, ctx, "", fail
	}
	defer gdi.NewProc("SelectObject").Call(mem, old)
	gdi.NewProc("SetStretchBltMode").Call(mem, 4)
	var sx, sy uintptr
	rop := uintptr(0x00cc0020) // SRCCOPY; the isolated window source is a memory DC
	if ctx.pinned == "" {
		sx, sy = uintptr(ctx.left), uintptr(ctx.top)
		rop |= 0x40000000
	}
	ok, _, _ := gdi.NewProc("StretchBlt").Call(mem, 0, 0, uintptr(w), uintptr(h), source, sx, sy, uintptr(ctx.width), uintptr(ctx.height), rop)
	if ok == 0 {
		return nil, ctx, "", fail
	}
	drawCapturedCursor(mem, ctx, w, h)
	if flushed, _, _ := gdi.NewProc("GdiFlush").Call(); flushed == 0 {
		return nil, ctx, "", fail
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	copy(img.Pix, unsafe.Slice((*byte)(pixels), len(img.Pix)))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+2] = img.Pix[i+2], img.Pix[i]
		img.Pix[i+3] = 255
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: profile.quality}); err != nil {
		return nil, ctx, "", err
	}
	if out.Len() > 1400000 {
		return nil, ctx, "", errors.New("画面过大，请降低分辨率。")
	}
	if ctx.displayID != "" {
		fresh, err := displayGeometry(ctx.displayID)
		if err != nil || fresh.monitor != ctx.monitor {
			return nil, ctx, "", errors.New("显示器已变化，请刷新画面。")
		}
	} else if ctx.pinned != "" {
		fresh, err := windowGeometry(ctx.window, ctx.pinned)
		if err != nil || fresh.width != ctx.width || fresh.height != ctx.height {
			return nil, ctx, "", errors.New("窗口发生变化，请等待下一帧。")
		}
	}
	if err := captureDesktopAccess(); err != nil {
		return nil, ctx, "", err
	}
	return out.Bytes(), ctx, titleOf(ctx.window), nil
}

// Draw only the visible system cursor. Window mode must not show a cursor
// belonging to an overlapping application.
func drawCapturedCursor(dc uintptr, ctx screenContext, w, h int) {
	var c struct {
		Size, Flags uint32
		Handle      uintptr
		X, Y        int32
	}
	c.Size = uint32(unsafe.Sizeof(c))
	ok, _, _ := user.NewProc("GetCursorInfo").Call(uintptr(unsafe.Pointer(&c)))
	if ok == 0 || c.Flags != 1 || c.Handle == 0 {
		return
	}
	x, y := int(c.X)-ctx.left, int(c.Y)-ctx.top
	if x < 0 || y < 0 || x >= ctx.width || y >= ctx.height {
		return
	}
	if ctx.pinned != "" {
		hit, _, _ := user.NewProc("WindowFromPoint").Call(uintptr(uint32(c.X)) | uintptr(uint32(c.Y))<<32)
		root, _, _ := user.NewProc("GetAncestor").Call(hit, 2)
		if root != ctx.window {
			return
		}
	}
	var i struct {
		Icon, HotX, HotY uint32
		Mask, Color      uintptr
	}
	ok, _, _ = user.NewProc("GetIconInfo").Call(c.Handle, uintptr(unsafe.Pointer(&i)))
	if ok == 0 {
		return
	}
	if i.Mask != 0 {
		defer gdi.NewProc("DeleteObject").Call(i.Mask)
	}
	if i.Color != 0 {
		defer gdi.NewProc("DeleteObject").Call(i.Color)
	}
	bitmap := i.Color
	if bitmap == 0 {
		bitmap = i.Mask
	}
	var b struct {
		Type, Width, Height, Stride int32
		Planes, Bits                uint16
		Pixels                      uintptr
	}
	ok, _, _ = gdi.NewProc("GetObjectW").Call(bitmap, unsafe.Sizeof(b), uintptr(unsafe.Pointer(&b)))
	if ok == 0 {
		return
	}
	if i.Color == 0 {
		b.Height /= 2
	}
	if b.Width <= 0 || b.Height <= 0 {
		return
	}
	user.NewProc("DrawIconEx").Call(dc, uintptr((x-int(i.HotX))*w/ctx.width), uintptr((y-int(i.HotY))*h/ctx.height), c.Handle, uintptr(max(1, int(b.Width)*w/ctx.width)), uintptr(max(1, int(b.Height)*h/ctx.height)), 0, 0, 3)
}

// Native INPUT is 40 bytes on both supported Windows architectures (amd64, arm64).
type inputRecord struct {
	Kind uint32
	Pad  uint32
	Body [32]byte
}

func keyRecord(code uint16, unicode bool, up bool) inputRecord {
	r := inputRecord{Kind: 1}
	if unicode {
		*(*uint16)(unsafe.Pointer(&r.Body[2])) = code
		r.Body[4] = 4
	} else {
		*(*uint16)(unsafe.Pointer(&r.Body[0])) = code
		switch code {
		case 35, 36, 46, 91:
			r.Body[4] |= 1
		} // KEYEVENTF_EXTENDEDKEY
	}
	if up {
		r.Body[4] |= 2
	}
	return r
}
func mouseRecord(flags, data uint32) inputRecord {
	r := inputRecord{}
	*(*uint32)(unsafe.Pointer(&r.Body[8])) = data
	*(*uint32)(unsafe.Pointer(&r.Body[12])) = flags
	return r
}
func send(records []inputRecord) error {
	if len(records) == 0 {
		return nil
	}
	n, _, _ := sendInput.Call(uintptr(len(records)), uintptr(unsafe.Pointer(&records[0])), unsafe.Sizeof(records[0]))
	if int(n) != len(records) {
		return errors.New("系统未接受全部输入，请检查窗口权限及当前文字。")
	}
	return nil
}

func (d *winDesktop) releasePeerInput() {
	d.dragMu.Lock()
	defer d.dragMu.Unlock()
	d.releaseDragLocked()
}

func (d *winDesktop) releaseDragLocked() {
	if d.dragTimer != nil {
		d.dragTimer.Stop()
		d.dragTimer = nil
		d.dragGeneration++
		send([]inputRecord{mouseRecord(4, 0)})
	}
}

func (d *winDesktop) renewDragLocked() {
	if d.dragTimer != nil {
		d.dragTimer.Stop()
	}
	d.dragGeneration++
	generation := d.dragGeneration
	d.dragTimer = time.AfterFunc(3*time.Second, func() {
		d.dragMu.Lock()
		defer d.dragMu.Unlock()
		if generation == d.dragGeneration {
			d.releaseDragLocked()
		}
	})
}

func (d *winDesktop) control(gesture map[string]json.RawMessage, ctx screenContext) error {
	if err := captureDesktopAccess(); err != nil {
		return err
	}
	if ctx.displayID != "" {
		fresh, err := displayGeometry(ctx.displayID)
		if err != nil || fresh.monitor != ctx.monitor {
			d.dragMu.Lock()
			d.releaseDragLocked()
			d.dragMu.Unlock()
			return errors.New("显示器已变化，请刷新画面。")
		}
	}
	if raw, ok := gesture["padRelative"]; ok && len(gesture) == 1 {
		var v struct {
			Kind string   `json:"_0"`
			X    *float64 `json:"_1"`
			Y    *float64 `json:"_2"`
		}
		if json.Unmarshal(raw, &v) != nil || v.X == nil || v.Y == nil || math.Abs(*v.X) > 2048 || math.Abs(*v.Y) > 2048 {
			return errors.New("无效触摸板输入。")
		}
		if v.Kind == "dragUp" || v.Kind == "dragDown" || v.Kind == "dragMove" {
			d.dragMu.Lock()
			defer d.dragMu.Unlock()
			if v.Kind == "dragUp" {
				d.releaseDragLocked()
				return nil
			}
		}
		bounds := ctx
		if ctx.pinned != "" {
			fresh, err := windowGeometry(ctx.window, ctx.pinned)
			if err != nil || fresh.width != ctx.width || fresh.height != ctx.height || fresh.title != ctx.title {
				return errors.New("窗口已变化，请刷新画面。")
			}
			bounds = fresh
		}
		var point struct{ X, Y int32 }
		if ok, _, _ := user.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&point))); ok == 0 {
			return errors.New("无法读取鼠标位置。")
		}
		x := float64(int(point.X)-bounds.left) / float64(max(1, bounds.width-1))
		y := float64(int(point.Y)-bounds.top) / float64(max(1, bounds.height-1))
		endX, endY := max(0., min(1., x+*v.X)), max(0., min(1., y+*v.Y))
		if v.Kind != "move" && (x < 0 || x > 1 || y < 0 || y > 1) {
			return errors.New("请先将指针移入目标窗口。")
		}
		if v.Kind == "dragDown" {
			if ctx.pinned != "" {
				hit, _, _ := user.NewProc("WindowFromPoint").Call(uintptr(uint64(uint32(point.X)) | uint64(uint32(point.Y))<<32))
				root, _, _ := user.NewProc("GetAncestor").Call(hit, 2)
				if root != ctx.window {
					return errors.New("目标位置被遮挡。")
				}
			}
			d.releaseDragLocked()
			if err := send([]inputRecord{mouseRecord(2, 0)}); err != nil {
				return err
			}
			d.renewDragLocked()
			return nil
		}
		if v.Kind == "dragMove" {
			if d.dragTimer == nil {
				return nil
			}
			if *v.X != 0 || *v.Y != 0 {
				xx := bounds.left + int(math.Round(endX*float64(bounds.width-1)))
				yy := bounds.top + int(math.Round(endY*float64(bounds.height-1)))
				if ok, _, _ := user.NewProc("SetCursorPos").Call(uintptr(xx), uintptr(yy)); ok == 0 {
					d.releaseDragLocked()
					return errors.New("无法拖动指针。")
				}
			}
			d.renewDragLocked()
			return nil
		}
		// A relative move already has live, validated bounds. Do not serialize
		// it back to JSON or repeat the window/monitor lookup for every sample.
		if v.Kind == "move" {
			px, py := relativePoint(bounds, endX, endY)
			if ok, _, _ := user.NewProc("SetCursorPos").Call(uintptr(px), uintptr(py)); ok == 0 {
				return errors.New("无法移动指针。")
			}
			return nil
		}
		args := map[string]any{"_0": x, "_1": y}
		name := v.Kind
		switch name {
		case "secondary":
			name = "secondaryClick"
		case "wheel":
			name = "padWheel"
			args["_2"], args["_3"] = int(*v.X), int(*v.Y)
		case "double":
			name = "padDouble"
		case "drag":
			name = "padDrag"
			args["_2"], args["_3"] = endX, endY
		case "click":
		default:
			return errors.New("无效手势。")
		}
		data, err := json.Marshal(args)
		if err != nil {
			return err
		}
		return d.control(map[string]json.RawMessage{name: data}, ctx)
	}
	if raw, ok := gesture["pointerMove"]; ok && len(gesture) == 1 && ctx.pinned != "" {
		fresh, err := windowGeometry(ctx.window, ctx.pinned)
		if err != nil || fresh.width != ctx.width || fresh.height != ctx.height || fresh.title != ctx.title {
			return nil
		}
		x, y, _, err := coordinates(raw, fresh, 0)
		if err != nil {
			return err
		}
		if ok, _, _ := user.NewProc("SetCursorPos").Call(uintptr(x+fresh.left), uintptr(y+fresh.top)); ok == 0 {
			return errors.New("无法移动指针。")
		}
		return nil
	}
	current := ctx
	if ctx.pinned != "" {
		if top, _, _ := foreground.Call(); top != ctx.window {
			if _, err := windowGeometry(ctx.window, ctx.pinned); err != nil {
				return err
			}
			user.NewProc("SetForegroundWindow").Call(ctx.window)
			for i := 0; i < 10; i++ {
				if top, _, _ := foreground.Call(); top == ctx.window {
					break
				}
				time.Sleep(25 * time.Millisecond)
			}
		}
		fresh, err := windowGeometry(ctx.window, ctx.pinned)
		if err != nil {
			return err
		}
		if top, _, _ := foreground.Call(); top != ctx.window {
			return errors.New("Windows 未允许置前此窗口，请从整屏视图点选它。")
		}
		current = fresh
		ctx.left, ctx.top = fresh.left, fresh.top
	} else if ctx.displayID != "" {
		current.window, _, _ = foreground.Call()
	} else {
		current = geometry()
	}
	if current.width != ctx.width || current.height != ctx.height || (ctx.pinned != "" && current.title != ctx.title) {
		return errors.New("显示器已变化，请重新点按。")
	}
	if len(gesture) != 1 {
		return errors.New("无效手势。")
	}
	for name, raw := range gesture {
		switch name {
		case "padDouble", "secondaryClick", "padWheel", "pointerMove", "click", "scroll", "scrollPixels":
			maxDelta := 10
			if name == "padWheel" {
				maxDelta = 2048
			}
			if name == "scrollPixels" {
				maxDelta = 12000
			}
			x, y, delta, err := coordinates(raw, ctx, maxDelta)
			if err != nil {
				return err
			}
			x, y = x+ctx.left, y+ctx.top
			if ctx.pinned != "" && name != "scroll" && name != "scrollPixels" {
				packed := uintptr(uint64(uint32(x)) | uint64(uint32(y))<<32)
				hit, _, _ := user.NewProc("WindowFromPoint").Call(packed)
				root, _, _ := user.NewProc("GetAncestor").Call(hit, 2)
				if root != ctx.window {
					if name == "pointerMove" {
						return nil
					}
					return errors.New("目标位置被遮挡，请重新确认窗口。")
				}
			}
			if name == "scroll" || name == "scrollPixels" {
				// WM_MOUSEWHEEL carries its own screen location. Do not move the
				// desktop pointer when the viewer swipes a different region.
				packed := uintptr(uint64(uint32(x)) | uint64(uint32(y))<<32)
				hit, _, _ := user.NewProc("WindowFromPoint").Call(packed)
				if hit == 0 {
					return errors.New("未找到可滚动的窗口。")
				}
				if ctx.pinned != "" {
					root, _, _ := user.NewProc("GetAncestor").Call(hit, 2)
					if root != ctx.window {
						return errors.New("目标位置被遮挡，请重新确认窗口。")
					}
				}
				units := delta * 120
				if name == "scrollPixels" {
					units = delta * ctx.height / 4000
				}
				pos := uintptr(uint16(x)) | uintptr(uint16(y))<<16
				for units != 0 {
					step := min(32767, max(-32767, units))
					ok, _, _ := user.NewProc("PostMessageW").Call(hit, 0x020A, uintptr(uint16(step))<<16, pos)
					if ok == 0 {
						return errors.New("此窗口未接受滚动操作。")
					}
					units -= step
				}
				return nil
			}
			ok, _, _ := user.NewProc("SetCursorPos").Call(uintptr(x), uintptr(y))
			if ok == 0 {
				return errors.New("无法移动指针。")
			}
			if name == "pointerMove" {
				return nil
			}
			if name == "padDouble" {
				return send([]inputRecord{mouseRecord(2, 0), mouseRecord(4, 0), mouseRecord(2, 0), mouseRecord(4, 0)})
			}
			if name == "secondaryClick" {
				return send([]inputRecord{mouseRecord(8, 0), mouseRecord(16, 0)})
			}
			if name == "padWheel" {
				var extra struct {
					Y int `json:"_3"`
				}
				if json.Unmarshal(raw, &extra) != nil || extra.Y < -2048 || extra.Y > 2048 {
					return errors.New("滚动参数无效。")
				}
				var events []inputRecord
				if extra.Y != 0 {
					events = append(events, mouseRecord(0x800, uint32(int32(extra.Y*3))))
				}
				if delta != 0 {
					events = append(events, mouseRecord(0x1000, uint32(int32(-delta*3))))
				}
				if len(events) == 0 {
					return nil
				}
				return send(events)
			}
			if name == "click" {
				return send([]inputRecord{mouseRecord(2, 0), mouseRecord(4, 0)})
			}
			return errors.New("无效手势。")
		case "padDrag":
			var args map[string]float64
			if json.Unmarshal(raw, &args) != nil || len(args) != 4 {
				return errors.New("拖动位置无效。")
			}
			for _, key := range []string{"_0", "_1", "_2", "_3"} {
				if n, ok := args[key]; !ok || n < 0 || n > 1 {
					return errors.New("拖动位置无效。")
				}
			}
			move := func(x, y float64) error {
				xx, yy := ctx.left+int(math.Round(x*float64(ctx.width-1))), ctx.top+int(math.Round(y*float64(ctx.height-1)))
				if ctx.pinned != "" {
					hit, _, _ := user.NewProc("WindowFromPoint").Call(uintptr(uint64(uint32(xx)) | uint64(uint32(yy))<<32))
					root, _, _ := user.NewProc("GetAncestor").Call(hit, 2)
					if root != ctx.window {
						return errors.New("目标位置被遮挡。")
					}
				}
				if ok, _, _ := user.NewProc("SetCursorPos").Call(uintptr(xx), uintptr(yy)); ok == 0 {
					return errors.New("无法移动指针。")
				}
				return nil
			}
			if err := move(args["_0"], args["_1"]); err != nil {
				return err
			}
			if err := send([]inputRecord{mouseRecord(2, 0)}); err != nil {
				return err
			}
			defer send([]inputRecord{mouseRecord(4, 0)})
			for i := 1; i <= 8; i++ {
				t := float64(i) / 8
				time.Sleep(8 * time.Millisecond)
				if err := move(args["_0"]+(args["_2"]-args["_0"])*t, args["_1"]+(args["_3"]-args["_1"])*t); err != nil {
					return err
				}
			}
			return nil
		case "manualKey", "manualText":
			if geometry().window != ctx.window {
				return errors.New("前台窗口已切换。")
			}
			var p struct {
				Value string `json:"_0"`
			}
			if json.Unmarshal(raw, &p) != nil || len(p.Value) == 0 || len(p.Value) > 4096 {
				return errors.New("无效输入。")
			}
			if name == "manualKey" {
				if p.Value == "inputSource" {
					return send([]inputRecord{keyRecord(91, false, false), keyRecord(32, false, false), keyRecord(32, false, true), keyRecord(91, false, true)})
				}
				parts := strings.Split(p.Value, "|")
				code := map[string]uint16{"a": 65, "b": 66, "c": 67, "d": 68, "e": 69, "f": 70, "g": 71, "h": 72, "i": 73, "j": 74, "k": 75, "l": 76, "m": 77, "n": 78, "o": 79, "p": 80, "q": 81, "r": 82, "s": 83, "t": 84, "u": 85, "v": 86, "w": 87, "x": 88, "y": 89, "z": 90, "1": 49, "2": 50, "3": 51, "4": 52, "5": 53, "6": 54, "7": 55, "8": 56, "9": 57, "0": 48, "-": 189, "=": 187, "[": 219, "]": 221, "\\": 220, ";": 186, "'": 222, ",": 188, ".": 190, "/": 191, "`": 192, "F1": 112, "F2": 113, "F3": 114, "F4": 115, "F5": 116, "F6": 117, "F7": 118, "F8": 119, "F9": 120, "F10": 121, "F11": 122, "F12": 123, "←": 37, "→": 39, "↑": 38, "↓": 40, "⌫": 8, "↩": 13, "Home": 36, "End": 35, "Del": 46, "Esc": 27, "Tab": 9, "space": 32}[parts[len(parts)-1]]
				if code == 0 {
					return errors.New("无效按键。")
				}
				var mods []uint16
				var records []inputRecord
				for _, part := range parts[:len(parts)-1] {
					v := map[string]uint16{"Win": 91, "⌘": 17, "⌃": 17, "⌥": 18, "⇧": 16}[part]
					if v == 0 {
						return errors.New("无效按键。")
					}
					mods = append(mods, v)
					records = append(records, keyRecord(v, false, false))
				}
				records = append(records, keyRecord(code, false, false), keyRecord(code, false, true))
				for i := len(mods) - 1; i >= 0; i-- {
					records = append(records, keyRecord(mods[i], false, true))
				}
				return send(records)
			}
			var records []inputRecord
			for _, c := range p.Value {
				if unicode.IsControl(c) {
					return errors.New("无效输入。")
				}
			}
			for _, u := range utf16.Encode([]rune(p.Value)) {
				records = append(records, keyRecord(u, true, false), keyRecord(u, true, true))
			}
			return send(records)
		}
	}
	return errors.New("不支持的输入。")
}
