package desktop

import "unsafe"

const (
	wmDestroy    = 0x0002
	wmClose      = 0x0010
	wmDPIChanged = 0x02E0
)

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

func postWindow(hwnd uintptr, msg uint32, wparam, lparam uintptr) {
	user.NewProc("PostMessageW").Call(hwnd, uintptr(msg), wparam, lparam)
}

func dispatchMessages() {
	var msg winMessage
	for {
		ret, _, _ := user.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		user.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&msg)))
		user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
	}
}
