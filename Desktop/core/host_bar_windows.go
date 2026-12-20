package desktop

import (
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmBarStatus   = 0x8001
	wmBarShutdown = 0x8002
	barBlue       = 0xf06d00 // COLORREF: 00bbggrr
)

// An unowned tool window stays visible when the main window is minimized.
type hostBarWindow struct {
	owner              *panel
	hwnd, toggle, stop uintptr
	state              hostBarState
	compact            bool
	dpi                int32
}

func startHostBar(p *panel) (func(), error) {
	b := &hostBarWindow{owner: p}
	ready := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		err := b.create()
		ready <- err
		if err == nil {
			dispatchMessages()
		}
	}()
	if err := <-ready; err != nil {
		return nil, err
	}
	// Called under panel.mu. Do not synchronously enter the UI thread.
	p.notifyBar = func() { postWindow(b.hwnd, wmBarStatus, 0, 0) }
	return func() {
		p.mu.Lock()
		p.notifyBar = nil
		p.mu.Unlock()
		postWindow(b.hwnd, wmBarShutdown, 0, 0)
		<-done
	}, nil
}

func (b *hostBarWindow) create() error {
	instance, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := user.NewProc("LoadCursorW").Call(0, 32649)
	brush, _, _ := gdi.NewProc("CreateSolidBrush").Call(barBlue)
	cls := windowClass{name: windows.StringToUTF16Ptr("SparkSharkodeHostBar"), instance: instance,
		proc: windows.NewCallback(b.dispatch), cursor: cursor, background: brush}
	cls.size = uint32(unsafe.Sizeof(cls))
	if atom, _, err := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&cls))); atom == 0 {
		return err
	}
	const (
		topmostToolNoActivate = 0x00000008 | 0x00000080 | 0x08000000
		popupClipChildren     = 0x80000000 | 0x02000000
		childVisibleOwnerDraw = 0x40000000 | 0x10000000 | 0x0000000b
	)
	create := user.NewProc("CreateWindowExW")
	hwnd, _, err := create.Call(topmostToolNoActivate, uintptr(unsafe.Pointer(cls.name)), 0, popupClipChildren, 0, 0, 0, 0, 0, 0, instance, 0)
	if hwnd == 0 {
		return err
	}
	b.hwnd = hwnd
	for i, button := range []*uintptr{&b.toggle, &b.stop} {
		child, _, err := create.Call(0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("BUTTON"))), 0, childVisibleOwnerDraw,
			0, 0, 0, 0, hwnd, uintptr(i+1), instance, 0)
		if child == 0 {
			user.NewProc("DestroyWindow").Call(hwnd)
			return err
		}
		*button = child
	}
	barLabel(b.stop, "停止共享并结束本机的免验证重连")
	return nil
}

func barLabel(hwnd uintptr, title string) {
	user.NewProc("SetWindowTextW").Call(hwnd, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(title))))
}

func (b *hostBarWindow) update() {
	b.owner.mu.Lock()
	current := b.owner.bar
	b.owner.mu.Unlock()
	if current.mode == hostInactive {
		user.NewProc("KillTimer").Call(b.hwnd, 1)
		user.NewProc("ShowWindow").Call(b.hwnd, 0)
		b.state = current
		return
	}
	if current.since != b.state.since {
		b.compact = false
	}
	b.state = current
	b.layout()
}

func (b *hostBarWindow) px(n int32) uintptr {
	return uintptr((b.dpi*n + 48) / 96)
}

func roundBar(hwnd, w, h uintptr) {
	region, _, _ := gdi.NewProc("CreateRoundRectRgn").Call(0, 0, w+1, h+1, h, h)
	// The system owns the region after a successful SetWindowRgn.
	if ok, _, _ := user.NewProc("SetWindowRgn").Call(hwnd, region, 1); ok == 0 {
		gdi.NewProc("DeleteObject").Call(region)
	}
}

func (b *hostBarWindow) layout() {
	b.dpi = 96
	if get := user.NewProc("GetDpiForWindow"); get.Find() == nil {
		if dpi, _, _ := get.Call(b.hwnd); dpi > 0 {
			b.dpi = int32(dpi)
		}
	}
	var area rect
	const spiGetWorkArea = 0x30
	if ok, _, _ := user.NewProc("SystemParametersInfoW").Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&area)), 0); ok == 0 {
		width, _, _ := metric.Call(0)
		area.right = int32(width)
	}
	w, h, margin, stopWidth := b.px(298), b.px(44), b.px(6), b.px(76)
	x, y := (uintptr(area.left+area.right)-w)/2, uintptr(area.top)+b.px(12)
	action := "，收起"
	if b.compact {
		w = b.px(174)
		stopWidth = b.px(56)
		// Leave the maximize and close controls of other windows accessible.
		x, y = uintptr(area.right)-w-b.px(16), uintptr(area.top)+b.px(52)
		action = "，展开"
		user.NewProc("KillTimer").Call(b.hwnd, 1)
	} else {
		user.NewProc("SetTimer").Call(b.hwnd, 1, 1000, 0)
	}
	barLabel(b.hwnd, b.state.title(false))
	barLabel(b.toggle, b.state.title(false)+action)
	user.NewProc("MoveWindow").Call(b.toggle, 0, 0, w-stopWidth-2*margin, h, 1)
	user.NewProc("MoveWindow").Call(b.stop, w-stopWidth-margin, margin, stopWidth, h-2*margin, 1)
	roundBar(b.stop, stopWidth, h-2*margin)
	roundBar(b.hwnd, w, h)
	const showNoActivate = 0x0040 | 0x0010
	user.NewProc("SetWindowPos").Call(b.hwnd, ^uintptr(0), x, y, w, h, showNoActivate)
	user.NewProc("InvalidateRect").Call(b.toggle, 0, 0)
}

func (b *hostBarWindow) dispatch(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case wmBarStatus:
		b.update()
		return 0
	case 0x001a, 0x007e, wmDPIChanged: // settings, display or scale changed
		if b.state.mode != hostInactive {
			postWindow(hwnd, wmBarStatus, 0, 0)
		}
		return 0
	case 0x0021: // WM_MOUSEACTIVATE
		return 3 // MA_NOACTIVATE: handle the click without stealing focus
	case 0x0113: // WM_TIMER
		user.NewProc("InvalidateRect").Call(b.toggle, 0, 0)
		return 0
	case 0x002b: // WM_DRAWITEM
		b.draw((*barDrawItem)(unsafe.Pointer(lp)))
		return 1
	case 0x0111: // WM_COMMAND, BN_CLICKED
		if wp>>16 == 0 && b.state.mode != hostInactive {
			switch lp {
			case b.toggle:
				b.compact = !b.compact
				b.layout()
			case b.stop:
				shown := b.state
				go b.owner.stopSharing(&shown)
			}
		}
		return 0
	case wmClose:
		// Only a session event may hide this indicator.
		return 0
	case wmBarShutdown:
		user.NewProc("DestroyWindow").Call(hwnd)
		return 0
	case wmDestroy:
		user.NewProc("PostQuitMessage").Call(0)
		return 0
	}
	r, _, _ := user.NewProc("DefWindowProcW").Call(hwnd, uintptr(msg), wp, lp)
	return r
}

type barDrawItem struct {
	kind, id, item, action, state uint32
	window, dc                    uintptr
	bounds                        rect
	data                          uintptr
}

func (b *hostBarWindow) draw(d *barDrawItem) {
	fg, bg := uintptr(0xffffff), uintptr(barBlue)
	text := b.state.title(b.compact)
	if d.window == b.stop {
		text, fg, bg = "停止共享", 0x301fcc, 0xffffff
		if b.compact {
			text = "停止"
		}
	} else if b.compact {
		text += "  ‹"
	} else {
		text += "    " + b.state.elapsed(time.Now()) + "    ›"
	}
	if d.state&1 != 0 {
		bg = 0xffbaa7
	} // ODS_SELECTED
	dc := d.dc
	saved, _, _ := gdi.NewProc("SaveDC").Call(dc)
	brush, _, _ := gdi.NewProc("GetStockObject").Call(18) // DC_BRUSH
	gdi.NewProc("SetDCBrushColor").Call(dc, bg)
	user.NewProc("FillRect").Call(dc, uintptr(unsafe.Pointer(&d.bounds)), brush)
	font, _, _ := gdi.NewProc("CreateFontW").Call(-b.px(14), 0, 0, 0, 600, 0, 0, 0, 1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("Microsoft YaHei UI"))))
	gdi.NewProc("SelectObject").Call(dc, font)
	gdi.NewProc("SetTextColor").Call(dc, fg)
	gdi.NewProc("SetBkMode").Call(dc, 1)
	const singleLineCentered = 0x20 | 0x04 | 0x01
	user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(text))), ^uintptr(0), uintptr(unsafe.Pointer(&d.bounds)), singleLineCentered)
	gdi.NewProc("RestoreDC").Call(dc, saved)
	gdi.NewProc("DeleteObject").Call(font)
}
