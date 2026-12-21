//go:build darwin

package main

/*
#cgo LDFLAGS: -framework Security -framework Foundation
#cgo ios LDFLAGS: -framework LocalAuthentication
#include <stdlib.h>
char *sparkReadLogin(const char *key);
void sparkWriteLogin(const char *key, const char *value);
*/
import "C"
import "unsafe"

type keychain struct{}

func init() { account.SetLoginStore(keychain{}) }

func (keychain) ReadLogin(key string) string {
	k := C.CString(key)
	defer C.free(unsafe.Pointer(k))
	value := C.sparkReadLogin(k)
	if value == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(value))
	return C.GoString(value)
}

func (keychain) WriteLogin(key, value string) {
	k, v := C.CString(key), C.CString(value)
	defer C.free(unsafe.Pointer(k))
	defer C.free(unsafe.Pointer(v))
	C.sparkWriteLogin(k, v)
}
