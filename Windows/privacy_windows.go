package main

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Only the local host can select this mode before accepting a session.
// A visible local banner and a registered emergency disconnect remain in
// place. No physical input is intercepted or suppressed.
const privacyHotkey = 0x53a

var privacyError = errors.New("当前系统无法启用隐私屏，已停止共享。请检查系统版本、快捷键占用和显示器配置。")
var privacyClass = windows.StringToUTF16Ptr("SparkSharkodePrivacy")
var privacyProcedure = windows.NewCallback(func(window uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0x000f: // WM_PAINT
		var paint struct {
			dc              uintptr
			erase           uint32
			bounds          rect
			restore, update uint32
			reserve         [32]byte
		}
		dc, _, _ := user.NewProc("BeginPaint").Call(window, uintptr(unsafe.Pointer(&paint)))
		if dc != 0 {
			var bounds rect
			user.NewProc("GetClientRect").Call(window, uintptr(unsafe.Pointer(&bounds)))
			brush, _, _ := gdi.NewProc("GetStockObject").Call(4)
			user.NewProc("FillRect").Call(dc, uintptr(unsafe.Pointer(&bounds)), brush)
			gdi.NewProc("SetTextColor").Call(dc, 0x00ffffff)
			gdi.NewProc("SetBkMode").Call(dc, 1)
			text := windows.StringToUTF16Ptr("spark-sharkode   ·   远程共享中   ·   按 Ctrl + Shift + F11 断开并恢复本地显示")
			user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(text)), 0xffffffff, uintptr(unsafe.Pointer(&bounds)), 0x25)
			user.NewProc("EndPaint").Call(window, uintptr(unsafe.Pointer(&paint)))
		}
		return 0
	case wmClose, 0x007e: // WM_DISPLAYCHANGE
		user.NewProc("PostQuitMessage").Call(1)
		return 0
	}
	out, _, _ := user.NewProc("DefWindowProcW").Call(window, uintptr(msg), w, l)
	return out
})

func openPrivacyScreen(parent context.Context, emergency func()) (func(), error) {
	version := windows.RtlGetVersion()
	if version.MajorVersion < 10 || version.BuildNumber < 19041 {
		return nil, privacyError
	}
	ctx, cancel := context.WithCancel(parent)
	ready := make(chan bool, 1)
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		defer func() { close(ready) }()
		if captureDesktopAccess() != nil {
			return
		}
		if ok, _, _ := user.NewProc("RegisterHotKey").Call(0, privacyHotkey, 0x4006, 0x7a); ok == 0 {
			return
		}
		defer user.NewProc("UnregisterHotKey").Call(0, privacyHotkey)
		instance, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
		cls := windowClass{name: privacyClass, instance: instance, proc: privacyProcedure}
		cls.size = uint32(unsafe.Sizeof(cls))
		if atom, _, _ := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&cls))); atom == 0 {
			return
		}
		defer user.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(privacyClass)), instance)
		screens := monitors()
		if len(screens) == 0 {
			return
		}
		for _, m := range screens {
			// WS_EX_NOACTIVATE | LAYERED | TRANSPARENT | TOOLWINDOW | TOPMOST.
			// Exclude only the mask from capture; never hide the application itself.
			hwnd, _, _ := user.NewProc("CreateWindowExW").Call(0x080800a8, uintptr(unsafe.Pointer(privacyClass)), 0,
				0x80000000, uintptr(int32(m.left)), uintptr(int32(m.top)), uintptr(m.width), uintptr(m.height), 0, 0, instance, 0)
			if hwnd == 0 {
				return
			}
			defer user.NewProc("DestroyWindow").Call(hwnd)
			if ok, _, _ := user.NewProc("SetLayeredWindowAttributes").Call(hwnd, 0, 255, 2); ok == 0 {
				return
			}
			if ok, _, _ := user.NewProc("SetWindowDisplayAffinity").Call(hwnd, 0x11); ok == 0 {
				return
			}
			var affinity uint32
			if ok, _, _ := user.NewProc("GetWindowDisplayAffinity").Call(hwnd, uintptr(unsafe.Pointer(&affinity))); ok == 0 || affinity != 0x11 {
				return
			}
			user.NewProc("ShowWindow").Call(hwnd, 4)
			user.NewProc("UpdateWindow").Call(hwnd)
			if visible, _, _ := user.NewProc("IsWindowVisible").Call(hwnd); visible == 0 {
				return
			}
		}
		timer, _, _ := user.NewProc("SetTimer").Call(0, 0, 250, 0)
		if timer == 0 {
			return
		}
		defer user.NewProc("KillTimer").Call(0, timer)
		if ctx.Err() != nil {
			return
		}
		ready <- true
		for ctx.Err() == nil {
			var msg winMessage
			ret, _, _ := user.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(ret) <= 0 || msg.number == 0x0312 && msg.wparam == privacyHotkey ||
				msg.number == 0x0113 && (!slices.Equal(screens, monitors()) || captureDesktopAccess() != nil) {
				emergency()
				return
			}
			user.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&msg)))
			user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
		}
	}()
	finish := sync.OnceFunc(func() { cancel(); <-done })
	if !<-ready {
		finish()
		return nil, privacyError
	}
	return finish, nil
}
