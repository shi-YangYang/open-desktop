package main

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"spark-sharkode/Session"
	"strings"
	"time"
)

//go:embed devices.js
var devicesScript []byte

func (p *panel) bindOnce(name string) func(*session.Link) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	return func(l *session.Link) {
		p.mu.Lock()
		p.binding = "正在等待另一端确认绑定…"
		p.mu.Unlock()
		go func() {
			message := "已绑定设备，可在设备列表中查看或解除。"
			if err := p.account.BindDevice(l, name); err != nil {
				message = "本次未绑定：" + err.Error()
			}
			p.mu.Lock()
			p.binding = message
			p.mu.Unlock()
		}()
	}
}

func (p *panel) deviceRoutes(mux *http.ServeMux, route string) {
	mux.HandleFunc("GET "+route+"devices.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(devicesScript)
	})
	mux.HandleFunc("GET "+route+"devices", p.signedIn(func(w http.ResponseWriter, r *http.Request) {
		data, err := p.account.Devices()
		if err != nil {
			writeUpdate(w, 502, object{"error": err.Error()})
			return
		}
		writeUpdate(w, 200, json.RawMessage(data))
	}))
	mux.HandleFunc("POST "+route+"devices", p.signedIn(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Op, ID, Request string
			Hours           int
			Options         shareOptions
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&input) != nil {
			w.WriteHeader(400)
			return
		}
		var err error
		switch input.Op {
		case "arm":
			if !p.desktopReady() {
				w.WriteHeader(http.StatusConflict)
				return
			}
			p.mu.Lock()
			if p.busy() || p.confirmDevice == nil || input.Hours != 1 && input.Hours != 8 && input.Hours != 24 {
				p.mu.Unlock()
				w.WriteHeader(409)
				return
			}
			p.confirming = true
			generation := p.generation
			p.mu.Unlock()
			// Block new shares until the native owner confirmation returns.
			// A web message, remote click during a session, or server response
			// must never silently arm a device.
			deadline := time.Now().Add(15 * time.Second)
			confirmed := p.confirmDevice(input.ID, input.Hours) && time.Now().Before(deadline) && p.desktopReady()
			p.mu.Lock()
			confirmed = confirmed && p.generation == generation && r.Context().Err() == nil
			p.mu.Unlock()
			if confirmed {
				err = p.account.AuthorizeDevice(input.ID, input.Hours)
			}
			p.mu.Lock()
			p.confirming = false
			if generation != p.generation || r.Context().Err() != nil {
				p.account.ClearApprovals()
				confirmed = false
			}
			p.mu.Unlock()
			if !confirmed {
				w.WriteHeader(409)
				return
			}
		case "disarm":
			err = p.account.AuthorizeDevice(input.ID, 0)
		case "automatic":
			p.openHost(w, r, "", true, shareOptions{}, func() (*session.Link, error) { return p.account.OpenAuthorized(input.ID, input.Request) })
			return
		case "accept":
			p.openHost(w, r, "", false, input.Options, func() (*session.Link, error) { return p.account.AnswerDevice(input.ID, input.Request, true) })
			return
		case "decline":
			_, err = p.account.AnswerDevice(input.ID, input.Request, false)
		case "forget":
			err = p.account.ForgetDevice(input.ID)
			if err == nil {
				p.mu.Lock()
				p.binding = ""
				p.mu.Unlock()
			}
		default:
			w.WriteHeader(400)
			return
		}
		if err != nil {
			writeUpdate(w, 409, object{"error": err.Error()})
			return
		}
		w.WriteHeader(204)
	}))
}
