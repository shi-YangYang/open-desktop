package desktop

import (
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type windowsClipboard struct{}

var clipKernel = windows.NewLazySystemDLL("kernel32.dll")

func (windowsClipboard) sequence() uint32 {
	n, _, _ := user.NewProc("GetClipboardSequenceNumber").Call()
	return uint32(n)
}

func (windowsClipboard) read() (string, bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if captureDesktopAccess() != nil {
		return "", false
	}
	if ok, _, _ := user.NewProc("OpenClipboard").Call(0); ok == 0 {
		return "", false
	}
	defer user.NewProc("CloseClipboard").Call()
	for _, name := range []string{"ExcludeClipboardContentFromMonitorProcessing", "CanUploadToCloudClipboard", "CanIncludeInClipboardHistory"} {
		id, _, _ := user.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(name))))
		if present, _, _ := user.NewProc("IsClipboardFormatAvailable").Call(id); present != 0 {
			return "", true
		}
	}
	handle, _, _ := user.NewProc("GetClipboardData").Call(13)
	if handle == 0 {
		return "", true
	}
	size, _, _ := clipKernel.NewProc("GlobalSize").Call(handle)
	if size < 2 || size > 2*(maxClipText+1) {
		return "", true
	}
	ptr, _, _ := clipKernel.NewProc("GlobalLock").Call(handle)
	if ptr == 0 {
		return "", false
	}
	defer clipKernel.NewProc("GlobalUnlock").Call(handle)
	return syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), int(size/2))), true
}
func (c windowsClipboard) write(text string) bool {
	if !validClip(text) {
		return false
	}
	return c.copyLocal(text)
}
func (c windowsClipboard) copyLocal(text string) bool {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if captureDesktopAccess() != nil {
		return false
	}
	// A non-null message-only owner is required by EmptyClipboard.
	owner, _, _ := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("STATIC"))), 0, 0, 0, 0, 0, 0, ^uintptr(2), 0, 0, 0)
	if owner == 0 {
		return false
	}
	defer user.NewProc("DestroyWindow").Call(owner)
	if ok, _, _ := user.NewProc("OpenClipboard").Call(owner); ok == 0 {
		return false
	}
	defer user.NewProc("CloseClipboard").Call()
	chars, _ := windows.UTF16FromString(text)
	handle, _, _ := clipKernel.NewProc("GlobalAlloc").Call(0x42, uintptr(len(chars)*2))
	if handle == 0 {
		return false
	}
	ptr, _, _ := clipKernel.NewProc("GlobalLock").Call(handle)
	if ptr != 0 {
		copy(unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), len(chars)), chars)
		clipKernel.NewProc("GlobalUnlock").Call(handle)
		if ok, _, _ := user.NewProc("EmptyClipboard").Call(); ok != 0 {
			if n, _, _ := user.NewProc("SetClipboardData").Call(13, handle); n != 0 {
				return true
			}
		}
	}
	clipKernel.NewProc("GlobalFree").Call(handle)
	return false
}
