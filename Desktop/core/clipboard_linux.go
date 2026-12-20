//go:build linux && !android && cgo

package desktop

/*
#include <stdint.h>
typedef uint32_t (*GtkClipboardOp)(int, void*, int);
static inline uint32_t clipboardOp(GtkClipboardOp cb,int op,void *bytes,int size) {
	return cb ? cb(op,bytes,size) : 0;
}
*/
import "C"
import "unsafe"

var gtkClipboard C.GtkClipboardOp

//export SparkDesktopAttachClipboard
func SparkDesktopAttachClipboard(callback C.GtkClipboardOp) { gtkClipboard = callback }

type ubuntuClipboard struct{}

func (ubuntuClipboard) sequence() uint32 {
	return uint32(C.clipboardOp(gtkClipboard, 0, nil, 0))
}

func (ubuntuClipboard) read() (string, bool) {
	data := make([]byte, maxClipText)
	size := C.clipboardOp(gtkClipboard, 1, unsafe.Pointer(&data[0]), C.int(len(data)))
	if size == 0 || int(size) > len(data) {
		return "", false
	}
	text := string(data[:size])
	return text, validClip(text)
}

func (c ubuntuClipboard) write(text string) bool {
	return validClip(text) && c.copyLocal(text)
}

func (ubuntuClipboard) copyLocal(text string) bool {
	// The pointer is borrowed for this call only. The GTK owner copies the
	// string before scheduling a main-thread operation.
	return C.clipboardOp(gtkClipboard, 2, unsafe.Pointer(unsafe.StringData(text)), C.int(len(text))) == 1
}
