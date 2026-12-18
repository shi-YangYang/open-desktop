package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sys/windows"
)

func openBrowser(address string) error {
	return windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), windows.StringToUTF16Ptr(address), nil, nil, windows.SW_SHOWNORMAL)
}

func main() {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	defer ln.Close()
	ctx, end := signal.NotifyContext(context.Background(), os.Interrupt)
	defer end()
	route := "/" + uuid.NewString() + "/"
	local := &panel{interactive: captureDesktopAccess, virtual: displayService{}, privacy: openPrivacyScreen, audio: audioHub{capture: loopback}, clip: clipHub{system: windowsClipboard{}}, confirmDevice: func(id string, hours int) bool {
		if _, err := uuid.Parse(id); err != nil || len(id) != 36 {
			return false
		}
		return showMessage(fmt.Sprintf("确认授权已绑定设备 %s 在未来 %d 小时内无需逐次确认，即可查看桌面和操作键鼠？\n\n请核对设备列表中的编号。仅本次运行有效，锁屏、关闭程序、退出登录或手动停止共享会取消授权。", id[:8], hours), 0x134) == 6
	}, openBrowser: openBrowser, desktop: platformDesktop(), last: time.Now(), status: "尚未共享"}
	server := &http.Server{Handler: local.handler(ln.Addr().String(), route), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 4 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 30 * time.Second}
	defer server.Close()
	local.account.SetLoginStore(loginVault{})
	defer local.account.Close()
	defer local.stop()
	watch, stopWatch := context.WithCancel(ctx)
	defer stopWatch()
	go local.watchDesktop(watch)
	go func() {
		if err := server.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Print(err)
			end()
		}
	}()
	address := "http://" + ln.Addr().String() + route
	if err = openPanel(ctx, address); err == nil {
		return
	}
	if showMessage("无法启动内置窗口。请安装 Microsoft Edge WebView2 运行时。\n本次是否改用系统浏览器打开共享面板？", 0x34) != 6 {
		return
	}
	if err = openBrowser(address); err != nil {
		showMessage("无法打开本机共享面板。", 0x10)
		return
	}
	log.Print("spark-sharkode · 关闭此窗口或在共享面板点击停止共享即可断开。")
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			local.mu.Lock()
			idle := now.Sub(local.last)
			updating := local.update.busy
			local.mu.Unlock()
			if !updating && idle > 90*time.Second {
				return
			}
		}
	}
}
