//go:build !android && !ios

package update

import (
	"debug/buildinfo"
	"io"
	"os"
)

// Use the same format gate at publication and after authenticated download.
// The Tauri executable includes the original Windows Go archive entrypoint.
func ValidWindows(path string) bool {
	info, e := buildinfo.ReadFile(path)
	if e != nil || info.Path != "spark-sharkode/Windows" {
		return false
	}
	var arch, osName string
	for _, s := range info.Settings {
		if s.Key == "GOOS" {
			osName = s.Value
		}
		if s.Key == "GOARCH" {
			arch = s.Value
		}
	}
	return osName == "windows" && arch == "amd64"
}

func ValidDiskImage(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	if _, err = f.Seek(-512, io.SeekEnd); err != nil {
		return false
	}
	var footer [4]byte
	_, err = io.ReadFull(f, footer[:])
	return err == nil && string(footer[:]) == "koly"
}
