package desktop

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var noOutput = errors.New("no loopback stream")

type comObject struct{ table *[16]uintptr }

//go:uintptrescapes
func (c *comObject) invoke(slot int, args ...uintptr) bool {
	params := append([]uintptr{uintptr(unsafe.Pointer(c))}, args...)
	v, _, _ := syscall.SyscallN(c.table[slot], params...)
	runtime.KeepAlive(c)
	return int32(v) >= 0
}
func (c *comObject) release() { c.invoke(2) }

type mixFormat struct {
	tag, channels        uint16
	rate, bytesPerSecond uint32
	align, bits, extra   uint16
	validBits            uint16
	mask                 uint32
	subformat            windows.GUID
}

// Only eRender + AUDCLNT_STREAMFLAGS_LOOPBACK. No microphone endpoint,
// no background service and no content persisted to disk.
func loopback(ctx context.Context, started func(), emit func([]byte)) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if captureDesktopAccess() != nil || ctx.Err() != nil {
		return noOutput
	}
	if e := windows.CoInitializeEx(0, 0); e != nil && e != syscall.Errno(1) {
		return noOutput
	}
	defer windows.CoUninitialize()
	class, _ := windows.GUIDFromString("{BCDE0395-E52F-467C-8E3D-C4579291692E}")
	enumeratorID, _ := windows.GUIDFromString("{A95664D2-9614-4F35-A746-DE8DB63617E6}")
	clientID, _ := windows.GUIDFromString("{1CB9AD4C-DBFA-4C32-B178-C2F568A703B2}")
	recorderID, _ := windows.GUIDFromString("{C8ADBD64-E71E-48A0-A4DE-185C395CD317}")
	var devices, endpoint, client, capture *comObject
	hr, _, _ := windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&class)), 0, 23, uintptr(unsafe.Pointer(&enumeratorID)), uintptr(unsafe.Pointer(&devices)))
	if int32(hr) < 0 || devices == nil {
		return noOutput
	}
	defer devices.release()
	if !devices.invoke(4, 0, 0, uintptr(unsafe.Pointer(&endpoint))) || endpoint == nil {
		return noOutput
	}
	defer endpoint.release()
	if !endpoint.invoke(3, uintptr(unsafe.Pointer(&clientID)), 23, 0, uintptr(unsafe.Pointer(&client))) || client == nil {
		return noOutput
	}
	defer client.release()
	var format *mixFormat
	if !client.invoke(8, uintptr(unsafe.Pointer(&format))) || format == nil {
		return noOutput
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(format))
	tag := format.tag
	if tag == 0xfffe && format.extra >= 22 {
		tag = uint16(format.subformat.Data1)
	}
	channels, bytes, align := int(format.channels), int(format.bits/8), int(format.align)
	if channels < 1 || channels > 16 || format.rate < 16000 || format.rate > 384000 || align != channels*bytes || !(tag == 3 && bytes == 4 || tag == 1 && (bytes == 2 || bytes == 3 || bytes == 4)) {
		return noOutput
	}
	if !client.invoke(3, 0, 0x20000, 1000000, 0, uintptr(unsafe.Pointer(format)), 0) {
		return noOutput
	}
	if !client.invoke(14, uintptr(unsafe.Pointer(&recorderID)), uintptr(unsafe.Pointer(&capture))) || capture == nil {
		return noOutput
	}
	defer capture.release()
	if ctx.Err() != nil || !client.invoke(10) {
		return noOutput
	}
	defer client.invoke(11)
	started()
	mixer := downmix{rate: int(format.rate)}
	tick := time.NewTicker(12 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		if captureDesktopAccess() != nil {
			return noOutput
		}
		for ctx.Err() == nil {
			var available, n, flags uint32
			if !capture.invoke(5, uintptr(unsafe.Pointer(&available))) {
				return noOutput
			}
			if available == 0 {
				break
			}
			var ptr unsafe.Pointer
			if !capture.invoke(3, uintptr(unsafe.Pointer(&ptr)), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&flags)), 0, 0) {
				return noOutput
			}
			if n == 0 {
				break
			}
			if n > format.rate {
				capture.invoke(4, uintptr(n))
				return noOutput
			}
			if flags&2 == 0 && ptr != nil {
				data := unsafe.Slice((*byte)(ptr), int(n)*align)
				for i := 0; i < len(data); i += align {
					var mono float64
					for j := 0; j < channels; j++ {
						sample := data[i+j*bytes:]
						switch {
						case tag == 3:
							mono += float64(math.Float32frombits(binary.LittleEndian.Uint32(sample)))
						case bytes == 2:
							mono += float64(int16(binary.LittleEndian.Uint16(sample))) / 32768
						case bytes == 3:
							mono += float64(int32(sample[0])<<8|int32(sample[1])<<16|int32(sample[2])<<24) / 2147483648
						default:
							mono += float64(int32(binary.LittleEndian.Uint32(sample))) / 2147483648
						}
					}
					mixer.sample(mono/float64(channels), emit)
				}
			} else {
				mixer.packet = nil
				mixer.phase, mixer.count, mixer.sum = 0, 0, 0
			}
			if !capture.invoke(4, uintptr(n)) {
				return noOutput
			}
		}
	}
}
