package main

import (
	"context"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sys/windows"
)

func main() {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	defer ln.Close()
	ctx, end := signal.NotifyContext(context.Background(), os.Interrupt)
	defer end()
	route := "/" + uuid.NewString() + "/"
	local := &panel{desktop: platformDesktop(), last: time.Now(), status: "尚未共享"}
	defer local.stop()
	server := &http.Server{Handler: local.handler(ln.Addr().String(), route), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 4 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 30 * time.Second}
	defer server.Close()
	go func() {
		if err := server.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Print(err)
			end()
		}
	}()
	address := "http://" + ln.Addr().String() + route
	if err = windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), windows.StringToUTF16Ptr(address), nil, nil, windows.SW_SHOWNORMAL); err != nil {
		log.Print("无法打开本机共享面板：", err)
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
