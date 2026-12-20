package desktop

import (
	"context"
	"fmt"
	"golang.org/x/sys/windows"
	"sort"
	"strings"
	"time"
	"unsafe"
)

type displayService struct{}
type displayPath struct {
	Source struct {
		Adapter         [2]uint32
		ID, Mode, Flags uint32
	}
	Target struct {
		Adapter                                                                       [2]uint32
		ID, Mode, Technology, Rotation, Scaling, RateN, RateD, Scan, Available, Flags uint32
	}
	Flags uint32
}
type displayDeviceName struct {
	Kind, Size uint32
	Adapter    [2]uint32
	ID         uint32
	Name       [32]uint16
}
type displayMode struct {
	Device                            [32]uint16
	Version, Driver, Size, Extra      uint16
	Fields                            uint32
	Left, Top                         int32
	Orientation, Fixed                uint32
	Other                             [76]byte
	Bits, Width, Height, Flags, Hertz uint32
	Rest                              [8]uint32
}
type virtualPath struct {
	virtualTarget
	device, monitorID string
}

func displayPaths(flag uintptr) ([]displayPath, error) {
	var n, m uint32
	result, _, _ := user.NewProc("GetDisplayConfigBufferSizes").Call(flag, uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&m)))
	if result != 0 || n == 0 || n > 4096 || m > 8192 {
		return nil, virtualUnavailable
	}
	paths := make([]displayPath, n)
	modes := make([][16]uint32, max(1, m))
	result, _, _ = user.NewProc("QueryDisplayConfig").Call(flag, uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&paths[0])), uintptr(unsafe.Pointer(&m)), uintptr(unsafe.Pointer(&modes[0])), 0)
	if result != 0 || n > uint32(len(paths)) {
		return nil, virtualUnavailable
	}
	return paths[:n], nil
}
func resolveVirtual(all bool) ([]virtualPath, error) {
	flag := uintptr(2)
	if all {
		flag = 1
	}
	paths, err := displayPaths(flag)
	if err != nil {
		return nil, err
	}
	active := map[string]int{}
	eligible := map[string]int{}
	var result []virtualPath
	for _, path := range paths {
		name := displayDeviceName{Kind: 1, Adapter: path.Source.Adapter, ID: path.Source.ID}
		name.Size = uint32(unsafe.Sizeof(name))
		ok, _, _ := user.NewProc("DisplayConfigGetDeviceInfo").Call(uintptr(unsafe.Pointer(&name)))
		if ok != 0 {
			continue
		}
		device := windows.UTF16ToString(name.Name[:])
		number, match := strings.CutPrefix(device, `\\.\DISPLAY`)
		if !match || number == "" {
			continue
		}
		live := path.Flags&1 == 1
		if live {
			active[device]++
		}
		if path.Target.Available != 0 {
			eligible[device]++
		}
		// Only indirect virtual outputs. Never attach, detach, or substitute
		// physical, wireless or cloned paths on a matching source name.
		if path.Target.Technology != 17 || path.Target.Available == 0 {
			continue
		}
		id := fmt.Sprintf("%08x%08x-%d-%d", path.Target.Adapter[0], path.Target.Adapter[1], path.Target.ID, path.Source.ID)
		result = append(result, virtualPath{virtualTarget{id, "虚拟显示器 " + number, live}, device, "$display-" + number})
	}
	out := result[:0]
	for _, d := range result {
		if d.Active && active[d.device] == 1 || !d.Active && active[d.device] == 0 && eligible[d.device] == 1 {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func (displayService) targets() ([]virtualTarget, error) {
	paths, err := resolveVirtual(true)
	list := make([]virtualTarget, 0, len(paths))
	for _, p := range paths {
		list = append(list, p.virtualTarget)
	}
	return list, err
}
func changeVirtual(path virtualPath, enable bool) error {
	name, err := windows.UTF16PtrFromString(path.device)
	if err != nil {
		return err
	}
	var mode displayMode
	mode.Size = uint16(unsafe.Sizeof(mode))
	if mode.Size != 220 {
		return virtualUnavailable
	}
	ok, _, _ := user.NewProc("EnumDisplaySettingsW").Call(uintptr(unsafe.Pointer(name)), 0xfffffffe, uintptr(unsafe.Pointer(&mode)))
	if ok == 0 {
		return virtualUnavailable
	}
	mode.Fields = 0x20 | 0x80000 | 0x100000
	mode.Left, mode.Top = 0, 0
	if enable {
		if mode.Width == 0 || mode.Height == 0 {
			return virtualUnavailable
		}
		for _, screen := range monitors() {
			if int(mode.Left) < screen.left+screen.width {
				mode.Left, mode.Top = int32(screen.left+screen.width), int32(screen.top)
			}
		}
	} else {
		mode.Width, mode.Height = 0, 0
	}
	// Validate first and make only a dynamic change, not a registry edit.
	for _, flags := range []uintptr{2, 0} {
		result, _, _ := user.NewProc("ChangeDisplaySettingsExW").Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&mode)), 0, flags, 0)
		if result != 0 {
			return virtualUnavailable
		}
	}
	return nil
}

func (displayService) attach(ctx context.Context, base desktop, id string) (desktop, func(), error) {
	list, err := resolveVirtual(true)
	if err != nil {
		return nil, nil, err
	}
	for _, path := range list {
		if path.ID != id {
			continue
		}
		restore := func() {}
		if !path.Active {
			if err := changeVirtual(path, true); err != nil {
				return nil, nil, err
			}
			restore = func() {
				if rows, e := resolveVirtual(false); e == nil {
					for _, v := range rows {
						if v.ID == id && v.device == path.device && v.Active {
							if current, e := selectMonitor(monitors(), v.monitorID); e == nil && !current.primary {
								_ = changeVirtual(v, false)
							}
							return
						}
					}
				}
			}
		}
		for tries := 0; tries < 20 && ctx.Err() == nil; tries++ {
			if current, e := selectMonitor(monitors(), path.monitorID); e == nil {
				if rows, e := resolveVirtual(false); e == nil {
					for _, v := range rows {
						if v.ID == id && v.Active && v.device == path.device {
							return &scopedDisplay{base, current, virtualStillValid}, restore, nil
						}
					}
				}
			}
			time.Sleep(80 * time.Millisecond)
		}
		restore()
		break
	}
	return nil, nil, virtualUnavailable
}
func virtualStillValid(want monitor, keyboard bool) bool {
	m, e := selectMonitor(monitors(), want.id)
	if e != nil || m != want {
		return false
	}
	if keyboard {
		win, _, _ := foreground.Call()
		h, _, _ := user.NewProc("MonitorFromWindow").Call(win, 0)
		return win != 0 && h == want.handle
	}
	return true
}
