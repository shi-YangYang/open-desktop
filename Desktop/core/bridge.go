// The native window owns this core. Commands are ordinary in-process calls;
// a loopback listener exists only for streaming binary data with backpressure.
package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"net"
	"net/http"
	"runtime"
	"spark-sharkode/Session"
	"strings"
	"sync"
	"time"
)

type engine struct {
	ctx           context.Context
	cancel        context.CancelFunc
	panel         *panel
	commands      http.Handler
	streams       *http.Server
	address       string
	closePlatform func()
	lock          sync.RWMutex
}

type launchInfo struct {
	Platform string `json:"platform"`
	Stream   string `json:"stream"`
	Pinned   bool   `json:"pinned"`
	Error    string `json:"error,omitempty"`
}

func openEngine(downloads string) (*engine, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, errors.New("无法创建本机媒体通道。")
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &panel{account: session.NewDesktopAccount(ctx), status: "尚未共享", downloads: downloads}
	closePlatform, err := initPlatform(ctx, p)
	if err != nil {
		ln.Close()
		cancel()
		p.account.Close()
		return nil, err
	}
	route := "/" + uuid.NewString() + "/"
	addr := ln.Addr().String()
	origin := "tauri://localhost"
	if runtime.GOOS == "windows" {
		origin = "http://tauri.localhost"
	}
	e := &engine{ctx: ctx, cancel: cancel, panel: p, commands: p.commands(), closePlatform: closePlatform, address: "ws://" + addr + route}
	e.streams = &http.Server{
		Handler:           p.streams(addr, route, origin),
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 4 * time.Second,
		WriteTimeout: 20 * time.Second, IdleTimeout: 30 * time.Second,
	}
	go func() {
		if err := e.streams.Serve(ln); err != nil && err != http.ErrServerClosed {
			cancel()
			p.stop()
		}
	}()
	go p.watchDesktop(ctx)
	return e, nil
}

func (e *engine) close() {
	e.cancel()
	e.streams.Close()
	e.lock.Lock()
	defer e.lock.Unlock()
	e.panel.stop()
	e.panel.account.Close()
	e.closePlatform()
}

// Reuse the authenticated handlers without an HTTP control server, exposing
// neither a browser panel nor a network endpoint for starting a session.
type nativeResponse struct {
	bytes.Buffer
	headers http.Header
	code    int
}

func (w *nativeResponse) Header() http.Header    { return w.headers }
func (w *nativeResponse) WriteHeader(status int) { w.code = status }

type result struct {
	Status int    `json:"status"`
	Body   string `json:"body"`
}

func (e *engine) invoke(method, path, body string) result {
	if e == nil {
		return result{503, ""}
	}
	e.lock.RLock()
	defer e.lock.RUnlock()
	if e.ctx.Err() != nil {
		return result{503, ""}
	}
	if (method != "GET" && method != "POST") || len(path) > 80 || path == "" || strings.ContainsAny(path, ".?#%:\\") || strings.HasPrefix(path, "/") || len(body) > 65536 {
		return result{400, ""}
	}
	r, err := http.NewRequestWithContext(e.ctx, method, "/"+path, strings.NewReader(body))
	if err != nil {
		return result{400, ""}
	}
	r.Header.Set("Content-Type", "application/json")
	w := &nativeResponse{headers: make(http.Header), code: 200}
	e.commands.ServeHTTP(w, r)
	return result{w.code, w.String()}
}

func encodeResponse(v any) string { b, _ := json.Marshal(v); return string(b) }
