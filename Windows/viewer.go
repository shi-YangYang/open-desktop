package main

import (
	_ "embed"
	"encoding/binary"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"spark-sharkode/Session"
)

//go:embed viewer.js
var viewerScript []byte

func localSocket(addr string, w http.ResponseWriter, r *http.Request) (*websocket.Conn, error) {
	up := websocket.Upgrader{
		CheckOrigin:      func(r *http.Request) bool { return r.Header.Get("Origin") == "http://"+addr },
		HandshakeTimeout: 4 * time.Second,
		WriteBufferSize:  32 << 10,
	}
	return up.Upgrade(w, r, nil)
}

func (p *panel) viewerRoutes(mux *http.ServeMux, addr, route string) {
	mux.HandleFunc("GET "+route+"viewer.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(viewerScript)
	})
	mux.HandleFunc("GET "+route+"viewer", p.signedIn(func(w http.ResponseWriter, r *http.Request) {
		ws, err := localSocket(addr, w, r)
		if err != nil {
			return
		}
		defer ws.Close()
		ws.SetReadLimit(4096)
		_ = ws.SetReadDeadline(time.Now().Add(6 * time.Second))
		var request struct {
			Link, Device, BindName string
			RelayOnly              bool
		}
		if ws.ReadJSON(&request) != nil {
			return
		}
		p.mu.Lock()
		if p.link != nil || p.opening || p.confirming || p.viewers >= 6 || p.update.busy || p.update.installed != "" {
			p.mu.Unlock()
			_ = ws.WriteJSON(object{"kind": "ended", "body": "请先结束本机共享或更新，最多同时连接 6 台设备。"})
			return
		}
		p.viewers++
		p.mu.Unlock()
		defer func() { p.mu.Lock(); p.viewers--; p.mu.Unlock() }()
		// Invitations never enter the URL, browser history or logs. Account
		// binds them to the selected HTTPS origin and cancels on logout.
		var call *session.DeviceCall
		if request.Device != "" {
			call, err = p.account.RequestDevice(request.Device, request.RelayOnly)
			if err != nil {
				_ = ws.WriteJSON(object{"kind": "ended", "body": err.Error()})
				return
			}
			request.BindName = ""
		}
		ws.SetReadLimit(128 << 10)
		_ = ws.SetReadDeadline(time.Time{})
		var current atomic.Pointer[session.Link]
		var canClip atomic.Bool
		disconnected := make(chan struct{})
		go func() {
			defer func() {
				close(disconnected)
				if call != nil {
					call.Cancel()
				}
				if l := current.Load(); l != nil {
					p.clip.disable(l)
					l.Close()
				}
			}()
			for {
				var m struct{ Kind, Body string }
				if ws.ReadJSON(&m) != nil {
					return
				}
				l := current.Load()
				if l == nil {
					return
				}
				switch m.Kind {
				case "file", "tune", "sound":
					if parseAux(m.Body).Type == m.Kind && len(m.Body) < 65000 {
						_ = l.Send("aux", m.Body, nil)
					}
				case "clip":
					enabled := false
					if m.Body == "on" && canClip.Load() {
						enabled = p.clip.enable(l)
					} else {
						p.clip.disable(l)
					}
					_ = sendAux(l, object{"type": "clipState", "enabled": enabled})
				case "list", "select", "seen", "shown", "action", "refresh", "suspend":
					if l.Send(m.Kind, m.Body, nil) != nil && l.Bitrate() != 0 {
						return
					}
				default:
					return
				}
			}
		}()
		var l *session.Link
		if call != nil {
			_ = ws.WriteJSON(object{"kind": "pending", "body": "正在等待对方同意，45 秒内有效…"})
			l, err = call.AwaitConnection()
		} else {
			l, err = p.account.OpenViewer(request.Link, request.RelayOnly)
		}
		if err != nil {
			_ = ws.WriteJSON(object{"kind": "ended", "body": err.Error()})
			return
		}
		defer l.Close()
		defer p.clip.disable(l)
		current.Store(l)
		select {
		case <-disconnected:
			return
		default:
		}
		bind := p.bindOnce(request.BindName)
		for {
			event := l.Next()
			if event != nil && event.Kind == "connected" && bind != nil {
				bind(l)
				bind = nil
			}
			if event != nil {
				switch event.Kind {
				case "offline", "ended":
					canClip.Store(false)
					p.clip.disable(l)
				case "aux":
					msg := parseAux(event.Body)
					switch msg.Type {
					case "hello":
						canClip.Store(msg.Clipboard)
						if !msg.Clipboard {
							p.clip.disable(l)
						}
					case "clipState":
						p.clip.peer(l, msg.Enabled)
						if !msg.Enabled {
							p.clip.disable(l)
						}
					case "clipText":
						p.clip.receive(l, msg.Text)
						continue
					}
				}
			}
			if event == nil || sendViewerEvent(ws, event, l.Direct()) != nil {
				return
			}
		}
	}))
}

// JPEG and AVCC stay binary throughout the loopback bridge; only the small
// metadata header is JSON. Write through the WebSocket writer to avoid a
// full-frame copy, including on constrained relay links.
func sendViewerEvent(ws *websocket.Conn, e *session.Event, direct bool) error {
	_ = ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if e.Kind != "frame" && e.Kind != "directFrame" {
		return ws.WriteJSON(object{"kind": e.Kind, "body": e.Body, "direct": direct})
	}
	w, err := ws.NextWriter(websocket.BinaryMessage)
	if err != nil {
		return err
	}
	var header [5]byte
	if e.Kind == "directFrame" {
		header[0] = 1
	}
	binary.BigEndian.PutUint32(header[1:], uint32(len(e.Body)))
	if _, err = w.Write(header[:]); err != nil {
		return err
	}
	if _, err = w.Write([]byte(e.Body)); err != nil {
		return err
	}
	if _, err = w.Write(e.Data); err != nil {
		return err
	}
	return w.Close()
}
