package main

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/skip2/go-qrcode"
	"spark-sharkode/Session"
)

//go:embed panel/index.html
var page []byte

//go:embed panel/dist/app.js
var panelScript []byte

//go:embed panel/dist/style.css
var panelStyle []byte

// Only the local, randomly addressed control panel may start a session. No key
// is saved. Starting, closing the tab or pressing Stop invalidates old work.
type panel struct {
	account       *session.Account
	openBrowser   func(string) error
	update        updater
	mu            sync.Mutex
	desktop       desktop
	last          time.Time
	status        string
	generation    int
	opening       bool
	viewers       int
	codec         encoderBridge
	binding       string
	trusted       bool
	clip          clipHub
	side          sideChannel
	audio         audioHub
	privacy       privacyScreen
	virtual       virtualService
	interactive   func() error
	confirmDevice func(string, int) bool
	confirming    bool
	link          *session.Link
	cancel        context.CancelFunc
	done          chan struct{}
	qr            string
}

// Check before native confirmation and again before opening a share.
// Continue checking while a tab is paused: there may be no capture calls.
func (p *panel) desktopReady() bool {
	if p.interactive == nil || p.interactive() == nil {
		return true
	}
	p.mu.Lock()
	active := p.link != nil || p.opening || p.confirming
	p.account.ClearApprovals()
	p.mu.Unlock()
	if active {
		p.stop()
	}
	return false
}

func (p *panel) watchDesktop(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			p.desktopReady()
		}
	}
}

func (p *panel) stop() {
	p.mu.Lock()
	p.generation++
	p.opening = false
	p.trusted = false
	if p.account != nil {
		p.account.ClearApprovals()
	}
	if p.cancel != nil {
		p.cancel()
	}
	if p.link != nil {
		p.link.Close()
	}
	done := p.done
	p.cancel, p.link, p.done = nil, nil, nil
	p.qr, p.status = "", "已停止共享"
	p.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (p *panel) open(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Server, Key, BindName string
		Options               shareOptions
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil {
		w.WriteHeader(400)
		return
	}
	p.openHost(w, r, input.BindName, false, input.Options, func() (*session.Link, error) {
		return p.account.OpenHost(input.Server, input.Key)
	})
}

// Call with mu held. Several viewers may coexist; hosting or installing is exclusive.
func (p *panel) exclusive() bool {
	return p.link != nil || p.opening || p.confirming || p.update.busy || p.update.installed != ""
}

func (p *panel) busy() bool {
	return p.exclusive() || p.viewers != 0
}

func (p *panel) openHost(w http.ResponseWriter, r *http.Request, name string, trusted bool, options shareOptions, open func() (*session.Link, error)) {
	if !p.desktopReady() {
		w.WriteHeader(http.StatusConflict)
		return
	}
	p.mu.Lock()
	if p.busy() {
		p.mu.Unlock()
		w.WriteHeader(409)
		return
	}
	p.generation++
	id := p.generation
	p.opening = true
	p.status = "正在连接中转服务器…"
	p.mu.Unlock()
	link, err := open()
	if !p.desktopReady() {
		if link != nil {
			link.Close()
		}
		w.WriteHeader(http.StatusConflict)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.generation != id || r.Context().Err() != nil {
		if link != nil {
			link.Close()
		}
		if p.generation == id {
			p.opening = false
			p.status = "操作已取消"
		}
		return
	}
	p.opening = false
	if err != nil {
		p.status = err.Error()
		w.WriteHeader(400)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	p.link, p.cancel, p.done = link, cancel, done
	p.trusted = trusted
	p.status = "等待设备连接"
	if invite := link.Invite(); invite != "" {
		p.status = "等待配对"
		if img, e := qrcode.Encode(invite, qrcode.Medium, 260); e == nil {
			p.qr = "data:image/png;base64," + base64.StdEncoding.EncodeToString(img)
		}
	}
	go func() {
		defer close(done)
		defer cancel()
		defer link.Close()
		host := &host{desktop: p.desktop, codec: &p.codec, bind: p.bindOnce(name), options: options, clip: &p.clip, side: &p.side, audio: &p.audio, privacy: p.privacy, virtual: p.virtual}
		host.run(ctx, link, func(message string) {
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.generation == id {
				p.status = message
			}
		})
		p.mu.Lock()
		if p.generation == id {
			p.link, p.cancel, p.done = nil, nil, nil
			p.qr = ""
			p.trusted = false
		}
		p.mu.Unlock()
	}()
	w.WriteHeader(204)
}

func (p *panel) handler(addr, route string) http.Handler {
	mux := http.NewServeMux()
	p.accountRoutes(mux, route)
	p.viewerRoutes(mux, addr, route)
	p.encoderRoutes(mux, addr, route)
	p.deviceRoutes(mux, route)
	p.sideRoutes(mux, addr, route)
	mux.HandleFunc("GET "+route+"virtual", p.signedIn(func(w http.ResponseWriter, r *http.Request) {
		if p.virtual == nil {
			writeUpdate(w, 200, []virtualTarget{})
			return
		}
		rows, err := p.virtual.targets()
		if err != nil {
			writeUpdate(w, 409, object{"error": err.Error()})
			return
		}
		writeUpdate(w, 200, rows)
	}))
	mux.HandleFunc("GET "+route+"app.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write(panelScript)
	})
	mux.HandleFunc("GET "+route+"style.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Write(panelStyle)
	})
	mux.HandleFunc("GET "+route+"{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; connect-src 'self' ws://"+addr+"; img-src data: blob:; style-src 'self' 'unsafe-inline'; script-src 'self'; worker-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Write(page)
	})
	mux.HandleFunc("GET "+route+"status", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.last = time.Now()
		invite, seconds := "", 0
		if p.link != nil {
			invite, seconds = p.link.Invite(), p.link.InviteSeconds()
		}
		if seconds == 0 {
			invite, p.qr = "", ""
		}
		var download object
		if task, offer := p.update.transfer, p.update.offer; task != nil && offer != nil {
			download = object{"received": task.Received(), "size": offer.Size}
		}
		status := object{
			"download": download, "viewers": p.viewers, "binding": p.binding, "trusted": p.trusted, "clipboard": p.clip.enabled(p.link), "side": p.side.current(p.link), "sound": p.audio.allowed(p.link), "playing": p.audio.playing(p.link),
			"account": p.accountState("status", ""), "active": p.opening || p.link != nil, "status": p.status,
			"link": invite, "seconds": seconds, "qr": p.qr, "installed": p.update.installed,
		}
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(status)
	})
	mux.HandleFunc("GET "+route+"updates", p.signedIn(p.updateConfig))
	mux.HandleFunc("POST "+route+"updates/auto", p.signedIn(p.saveAutoCheck))
	mux.HandleFunc("POST "+route+"updates/check", p.signedIn(p.checkUpdate))
	mux.HandleFunc("POST "+route+"updates/install", p.signedIn(p.installUpdate))
	mux.HandleFunc("POST "+route+"updates/cancel", p.signedIn(p.cancelUpdate))
	mux.HandleFunc("POST "+route+"sound-stop", p.signedIn(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		l := p.link
		p.mu.Unlock()
		if l != nil {
			p.audio.detach(l)
			_ = sendAux(l, object{"type": "sound", "enabled": false, "revoked": true})
		}
		w.WriteHeader(204)
	}))
	mux.HandleFunc("POST "+route+"clip-stop", p.signedIn(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		l := p.link
		p.mu.Unlock()
		if l != nil {
			p.clip.disable(l)
			_ = sendAux(l, object{"type": "clipState", "enabled": false, "revoked": true})
		}
		w.WriteHeader(204)
	}))
	mux.HandleFunc("POST "+route+"start", p.signedIn(p.open))
	mux.HandleFunc("POST "+route+"stop", func(w http.ResponseWriter, r *http.Request) { p.stop(); w.WriteHeader(204) })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != addr || r.Method == "POST" && r.Header.Get("Origin") != "http://"+addr {
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}
