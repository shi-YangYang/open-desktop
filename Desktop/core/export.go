//go:build cgo

package desktop

/*
#include <stdlib.h>
*/
import "C"

import (
	"runtime"
	"sync"
	"unsafe"
)

// The app has exactly one engine. No Go object or borrowed string is retained
// by Rust, and every returned C string is freed by SparkDesktopFree.
var desktopCore struct {
	sync.Mutex
	app *engine
}

//export SparkDesktopStart
func SparkDesktopStart(downloads *C.char) *C.char {
	desktopCore.Lock()
	defer desktopCore.Unlock()
	if desktopCore.app == nil {
		app, err := openEngine(C.GoString(downloads))
		if err != nil {
			return C.CString(encodeResponse(launchInfo{Error: err.Error()}))
		}
		desktopCore.app = app
	}
	app := desktopCore.app
	return C.CString(encodeResponse(launchInfo{Platform: runtime.GOOS, Stream: app.address, Pinned: app.panel.pinned}))
}

//export SparkDesktopInvoke
func SparkDesktopInvoke(method, path, body *C.char) *C.char {
	desktopCore.Lock()
	app := desktopCore.app
	desktopCore.Unlock()
	return C.CString(encodeResponse(app.invoke(C.GoString(method), C.GoString(path), C.GoString(body))))
}

//export SparkDesktopFree
func SparkDesktopFree(ptr *C.char) { C.free(unsafe.Pointer(ptr)) }

//export SparkDesktopStop
func SparkDesktopStop() {
	desktopCore.Lock()
	app := desktopCore.app
	desktopCore.app = nil
	desktopCore.Unlock()
	if app != nil {
		app.close()
	}
}
