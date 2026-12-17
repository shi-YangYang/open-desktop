package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

// The main thread owns both the window and the WebView2 STA. The page can
// only request these window actions, never a file, command or arbitrary URL.
const (
	wmDestroy       = 0x0002
	wmMove          = 0x0003
	wmSize          = 0x0005
	wmSetFocus      = 0x0007
	wmClose         = 0x0010
	wmGetMinMaxInfo = 0x0024
	wmNCCalcSize    = 0x0083
	wmNCHitTest     = 0x0084
	wmNCLButtonDown = 0x00A1
	wmDPIChanged    = 0x02E0
	wmSystemCommand = 0x0112
)

type panelWindow struct {
	view      *edge.Chromium
	dpi       int32
	maximized bool
}

type windowClass struct {
	size, style                        uint32
	proc                               uintptr
	classExtra, windowExtra            int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
	smallIcon                          uintptr
}

type winMessage struct {
	window         uintptr
	number         uint32
	wparam, lparam uintptr
	time           uint32
	x, y           int32
	private        uint32
}

func (p *panelWindow) px(value int32) int32 {
	return max(1, (p.dpi*value+48)/96)
}

func zoomed(hwnd uintptr) bool {
	v, _, _ := user.NewProc("IsZoomed").Call(hwnd)
	return v != 0
}

func postWindow(hwnd uintptr, msg uint32, wparam, lparam uintptr) {
	user.NewProc("PostMessageW").Call(hwnd, uintptr(msg), wparam, lparam)
}

func (p *panelWindow) dispatch(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case wmNCCalcSize:
		// Use the whole client rectangle. A maximized window must still leave
		// the taskbar accessible on whichever monitor currently contains it.
		if wp != 0 && zoomed(hwnd) {
			monitor, _, _ := user.NewProc("MonitorFromWindow").Call(hwnd, 2)
			var info struct {
				size         uint32
				screen, work rect
				flags        uint32
			}
			info.size = uint32(unsafe.Sizeof(info))
			if ok, _, _ := user.NewProc("GetMonitorInfoW").Call(monitor, uintptr(unsafe.Pointer(&info))); ok != 0 {
				*(*rect)(unsafe.Pointer(lp)) = info.work
			}
		}
		return 0
	case wmNCHitTest:
		if zoomed(hwnd) {
			return 1
		}
		var r rect
		user.NewProc("GetWindowRect").Call(hwnd, uintptr(unsafe.Pointer(&r)))
		x, y := int32(int16(lp)), int32(int16(lp>>16))
		return resizeHit(x-r.left, y-r.top, r.right-r.left, r.bottom-r.top, p.px(5))
	case wmGetMinMaxInfo:
		const minTrackPoint = 3
		points := (*[5][2]int32)(unsafe.Pointer(lp))
		points[minTrackPoint] = [2]int32{p.px(800), p.px(550)}
		return 0
	case wmDPIChanged:
		p.dpi = int32(wp & 0xffff)
		box := *(*rect)(unsafe.Pointer(lp))
		user.NewProc("SetWindowPos").Call(hwnd, 0, uintptr(box.left), uintptr(box.top), uintptr(box.right-box.left), uintptr(box.bottom-box.top), 0x14)
		return 0
	case wmSize:
		if p.view != nil && wp != 1 {
			maximized := zoomed(hwnd)
			margin := p.px(5)
			if maximized {
				margin = 0
			}
			p.view.SetPadding(edge.Rect{Top: margin, Left: margin, Right: margin, Bottom: margin})
			p.view.Resize()
			if p.maximized != maximized {
				p.maximized = maximized
				if maximized {
					p.view.Eval("document.documentElement.setAttribute('data-maximized','')")
				} else {
					p.view.Eval("document.documentElement.removeAttribute('data-maximized')")
				}
			}
		}
		return 0
	case wmMove:
		if p.view != nil {
			_ = p.view.NotifyParentWindowPositionChanged()
		}
	case wmSetFocus:
		if p.view != nil {
			p.view.Focus()
		}
	case wmClose:
		if p.view != nil {
			p.view.ShuttingDown()
			p.view = nil
		}
		user.NewProc("DestroyWindow").Call(hwnd)
		return 0
	case wmDestroy:
		user.NewProc("PostQuitMessage").Call(0)
		return 0
	}
	value, _, _ := user.NewProc("DefWindowProcW").Call(hwnd, uintptr(msg), wp, lp)
	return value
}

func (p *panelWindow) create() (uintptr, error) {
	instance, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := user.NewProc("LoadCursorW").Call(0, 32512)
	icon, _, _ := user.NewProc("LoadIconW").Call(0, 32512)
	cls := windowClass{name: windows.StringToUTF16Ptr("SparkSharkodeDesktop"), instance: instance, icon: icon, cursor: cursor, background: 6, proc: windows.NewCallback(p.dispatch)}
	cls.size = uint32(unsafe.Sizeof(cls))
	if atom, _, err := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&cls))); atom == 0 {
		return 0, err
	}
	p.dpi = 96
	if fn := user.NewProc("GetDpiForSystem"); fn.Find() == nil {
		if dpi, _, _ := fn.Call(); dpi > 0 {
			p.dpi = int32(dpi)
		}
	}
	x, _, _ := metric.Call(0)
	y, _, _ := metric.Call(1)
	width, height := min(p.px(1020), int32(x)), min(p.px(680), int32(y))
	const overlappedWindow = 0x00cf0000
	hwnd, _, err := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(cls.name)), uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("spark-sharkode"))),
		overlappedWindow, uintptr((int32(x)-width)/2), uintptr((int32(y)-height)/2), uintptr(width), uintptr(height), 0, 0, instance, 0)
	if hwnd == 0 {
		return 0, err
	}
	return hwnd, nil
}

func windowCommand(hwnd uintptr, command string) {
	switch command {
	case "drag":
		user.NewProc("ReleaseCapture").Call()
		pt, _, _ := user.NewProc("GetMessagePos").Call()
		postWindow(hwnd, wmNCLButtonDown, 2, pt)
	case "minimize":
		postWindow(hwnd, wmSystemCommand, 0xf020, 0)
	case "zoom":
		if zoomed(hwnd) {
			postWindow(hwnd, wmSystemCommand, 0xf120, 0)
		} else {
			postWindow(hwnd, wmSystemCommand, 0xf030, 0)
		}
	case "close":
		postWindow(hwnd, wmClose, 0, 0)
	}
}

func showMessage(content string, options uintptr) uintptr {
	r, _, _ := user.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(content))),
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("spark-sharkode"))), options)
	return r
}

func openPanel(ctx context.Context, address string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if _, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString(""); err != nil {
		return err
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	frame := &panelWindow{}
	hwnd, err := frame.create()
	if err != nil {
		return err
	}
	view := edge.NewChromium()
	view.DataPath = filepath.Join(base, "spark-sharkode", "WebView2")
	view.SetErrorCallback(func(error) {
		showMessage("内置窗口不可用，请检查 Microsoft Edge WebView2 运行时。", 0x10)
		// Environment initialization has its own nested message loop. If it
		// fails before a controller exists the package never returns to main.
		if frame.view == nil {
			os.Exit(1)
		}
	})
	view.MessageCallback = func(command string, _ *edge.ICoreWebView2, args *edge.ICoreWebView2WebMessageReceivedEventArgs) {
		if source, err := args.GetSource(); err == nil && source == address {
			windowCommand(hwnd, command)
		}
	}
	view.ProcessFailedCallback = func(_ *edge.ICoreWebView2, _ *edge.ICoreWebView2ProcessFailedEventArgs) {
		postWindow(hwnd, wmClose, 0, 0)
	}
	if !view.Embed(hwnd) {
		user.NewProc("DestroyWindow").Call(hwnd)
		return errors.New("WebView2 初始化失败")
	}
	frame.view = view
	margin := frame.px(5)
	view.SetPadding(edge.Rect{Top: margin, Left: margin, Right: margin, Bottom: margin})
	if settings, e := view.GetSettings(); e == nil {
		_ = settings.PutIsStatusBarEnabled(false)
		_ = settings.PutAreHostObjectsAllowed(false)
		_ = settings.PutIsZoomControlEnabled(false)
		settings.Release()
	}
	view.Navigate(address)
	user.NewProc("ShowWindow").Call(hwnd, 5)
	view.Resize()
	user.NewProc("UpdateWindow").Call(hwnd)
	stop := context.AfterFunc(ctx, func() { postWindow(hwnd, wmClose, 0, 0) })
	defer stop()
	var msg winMessage
	for {
		ret, _, _ := user.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		user.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&msg)))
		user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
	}
	runtime.KeepAlive(view)
	return nil
}
