//go:build linux && !android

package desktop

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"time"

	"spark-sharkode/Ubuntu"
)

func initPlatform(ctx context.Context, p *panel) (func(), error) {
	if os.Geteuid() == 0 {
		return nil, errors.New("请以当前桌面用户运行，不要使用 sudo。")
	}
	ui, err := ubuntu.Start()
	if err != nil {
		return nil, err
	}
	start, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	status, err := ui.Call(start, "prepare", nil)
	if err != nil {
		ui.Close()
		return nil, errors.New("无法启动系统共享组件，请重新安装 Ubuntu 客户端依赖。")
	}
	d := &ubuntuDesktop{ui: ui}
	p.desktop = d
	p.interactive = d.ready
	p.openDingTalk = func(address string) error {
		// GIO reports a missing scheme handler; starting xdg-open alone does not.
		launch, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		return exec.CommandContext(launch, "/usr/bin/gio", "open", address).Run()
	}
	p.openBrowser = ubuntu.OpenBrowser
	p.clip.system = ubuntuClipboard{}
	p.copyInvite = ubuntuClipboard{}.copyLocal
	p.audio.capture = ubuntuAudio
	p.account.SetLoginStore(ubuntu.LoginStore{})
	p.pinned = status.Pinned
	bar := make(chan struct{}, 1)
	if !p.pinned {
		p.notifyBar = func() {
			select {
			case bar <- struct{}{}:
			default:
			}
		}
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-ui.Done():
				p.stop()
				return
			case <-bar:
				p.mu.Lock()
				shown := p.bar
				p.mu.Unlock()
				if _, err := ui.Request("bar", object{"scope": shown.since.UnixNano(), "title": shown.title(false), "compact": shown.title(true), "elapsed": int(time.Since(shown.since).Seconds())}); err != nil {
					p.stopSharing(&shown)
				}
			case ev := <-ui.Events():
				switch ev.Event {
				case "revoked":
					// GNOME can revoke the chosen source while we are still
					// waiting for a scan, before there is a visible host bar.
					p.stopWhen(func() bool {
						return p.link != nil && ev.Scope != 0 && d.scope.Load() == ev.Scope
					})
				case "stop":
					p.mu.Lock()
					shown := p.bar
					p.mu.Unlock()
					if shown.since.UnixNano() == ev.Scope {
						p.stopSharing(&shown)
					}
				case "locked":
					// The portal has already closed. Recheck logind to distinguish
					// a lock from a user switch and handle a rapid unlock too.
					if p.desktopReady() {
						p.endHosting(nil, errDesktopLocked)
					}
				case "error":
					p.stop()
				}
			}
		}
	}()
	return ui.Close, nil
}
