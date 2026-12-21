package desktop

import (
	"context"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Only called with the validated login URL returned by the account provider.
// The control panel itself is never handed to an external browser.
func openLogin(address string) error {
	return windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), windows.StringToUTF16Ptr(address), nil, nil, windows.SW_SHOWNORMAL)
}

var queryWTS = windows.NewLazySystemDLL("wtsapi32.dll").NewProc("WTSQuerySessionInformationW")

// Query only this process's session. A secure desktop (including UAC) is
// not in itself evidence of a lock. Never open or interact with that desktop.
func windowsDesktopState() error {
	const (
		currentSession = 0xffffffff
		sessionInfoEx  = 25
	)
	// WTSINFOEXW level 1 prefix. Its union is aligned to 8 bytes on x64.
	var info *struct {
		level, padding, session, state, flags uint32
	}
	var size uint32
	ok, _, _ := queryWTS.Call(0, currentSession, sessionInfoEx, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&size)))
	if ok == 0 || info == nil {
		return errors.New("无法确认当前 Windows 会话。")
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(info)))
	if uintptr(size) < unsafe.Sizeof(*info) || info.level != 1 || info.state != windows.WTSActive {
		return errors.New("当前 Windows 会话未激活。")
	}
	switch info.flags {
	case 0: // WTS_SESSIONSTATE_LOCK on Windows 10 and newer
		return errDesktopLocked
	case 1:
		return captureDesktopAccess()
	default:
		return errors.New("无法确认 Windows 锁屏状态。")
	}
}

func initPlatform(_ context.Context, p *panel) (func(), error) {
	p.desktop = platformDesktop()
	p.interactive = windowsDesktopState
	p.virtual = displayService{}
	p.audio.capture = loopback
	p.clip.system = windowsClipboard{}
	p.copyInvite = windowsClipboard{}.copyLocal
	p.openDingTalk = func(address string) error {
		// Avoid the Windows "choose an app" dialog on PCs without DingTalk.
		key, err := registry.OpenKey(registry.CLASSES_ROOT, `dingtalk\shell\open\command`, registry.QUERY_VALUE)
		if err != nil {
			return err
		}
		key.Close()
		return openLogin(address)
	}
	p.openBrowser = openLogin
	p.account.SetLoginStore(loginVault{})
	return startHostBar(p)
}
