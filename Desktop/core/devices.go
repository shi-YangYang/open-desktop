package desktop

import (
	"encoding/json"
	"net/http"
	"spark-sharkode/Session"
	"strings"
)

// Invoked once, after the authenticated connection. The share form and the
// local accept action include permission to reconnect; viewers can only bind.
func (p *panel) bindOnce(name string, options shareOptions) func(*session.Link) {
	name = strings.TrimSpace(name)
	if name == "" && !options.Reconnect {
		return nil
	}
	return func(l *session.Link) {
		p.mu.Lock()
		generation := p.generation
		wasHost := p.link == l
		if name != "" {
			p.binding = "正在等待另一端确认绑定…"
		}
		p.mu.Unlock()
		go func() {
			message := p.finishBinding(l, name, options)
			p.mu.Lock()
			if p.generation == generation && (!wasHost || p.link == l) {
				p.binding = message
			}
			p.mu.Unlock()
		}()
	}
}

func (p *panel) finishBinding(l *session.Link, name string, options shareOptions) string {
	if name != "" {
		if err := p.account.BindDisplay(l, name, options.Virtual); err != nil {
			return "本次未绑定：" + err.Error()
		}
	}
	if !options.Reconnect || !l.Allows("unattended") {
		return "已绑定，可在设备列表中连接。"
	}
	if !p.desktopReady() || p.account.AllowReconnect(l, options.Virtual) != nil {
		return "已绑定，下次连接仍需验证。"
	}
	return ""
}

func (p *panel) deviceRoutes(mux *http.ServeMux, route string) {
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
			Edit            json.RawMessage
			Options         shareOptions
		}
		// Up to 96 account record keys may be included in a group edit.
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&input) != nil {
			w.WriteHeader(400)
			return
		}
		var err error
		switch input.Op {
		case "edit":
			err = p.account.EditDeviceNote(input.ID, string(input.Edit))
		case "group":
			err = p.account.EditDeviceGroup(string(input.Edit))
		case "disconnect":
			err = p.account.DisconnectDevice(input.ID)
		case "code":
			p.mu.Lock()
			busy := p.busy() && !p.waitingShare()
			p.mu.Unlock()
			if busy || !p.desktopReady() {
				w.WriteHeader(409)
				return
			}
			var code string
			code, err = p.account.DeviceCode(input.ID)
			if err == nil && p.desktopReady() {
				writeUpdate(w, 200, object{"code": code})
				return
			}
			w.WriteHeader(409)
			return
		case "verified":
			p.openHost(w, r, hostPlan{trusted: true, options: shareOptions{Reconnect: true}}, func() (*session.Link, error) { return p.account.OpenVerified(input.ID, input.Request) })
			return
		case "automatic":
			p.openHost(w, r, hostPlan{trusted: true}, func() (*session.Link, error) { return p.account.OpenAuthorized(input.ID, input.Request) })
			return
		case "accept":
			p.openHost(w, r, hostPlan{options: input.Options}, func() (*session.Link, error) { return p.account.AnswerDevice(input.ID, input.Request, true) })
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
