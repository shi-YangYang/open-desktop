package desktop

import (
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

type loginVault struct{}

func loginPath(key string) string {
	base, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "spark-sharkode", "login-"+key+".bin")
}

// Use current-user DPAPI, additionally binding ciphertext to the relay key.
// Protection failures never result in a plaintext file.
func protectLogin(key string, data []byte, encrypt bool) []byte {
	if len(data) == 0 || len(data) > 8192 {
		return nil
	}
	scope := []byte("spark-sharkode/login/" + key)
	entropy := windows.DataBlob{Size: uint32(len(scope)), Data: &scope[0]}
	input := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var output windows.DataBlob
	var err error
	if encrypt {
		err = windows.CryptProtectData(&input, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &output)
	} else {
		err = windows.CryptUnprotectData(&input, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &output)
	}
	if err != nil || output.Data == nil {
		return nil
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(output.Data))))
	return append([]byte(nil), unsafe.Slice(output.Data, output.Size)...)
}

func (loginVault) ReadLogin(key string) string {
	raw, err := os.ReadFile(loginPath(key))
	if err != nil {
		return ""
	}
	return string(protectLogin(key, raw, false))
}

func (loginVault) WriteLogin(key, value string) {
	path := loginPath(key)
	if path == "" {
		return
	}
	if value == "" {
		_ = os.Remove(path)
		return
	}
	data := protectLogin(key, []byte(value), true)
	if len(data) == 0 || os.MkdirAll(filepath.Dir(path), 0700) != nil {
		return
	}
	_ = os.WriteFile(path, data, 0600)
}
