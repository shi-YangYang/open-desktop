package desktop

import (
	"context"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Only called with the validated login URL returned by the account provider.
// The control panel itself is never handed to an external browser.
func openLogin(address string) error {
	return windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), windows.StringToUTF16Ptr(address), nil, nil, windows.SW_SHOWNORMAL)
}

func initPlatform(_ context.Context, p *panel) (func(), error) {
	p.desktop = platformDesktop()
	p.interactive = captureDesktopAccess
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
