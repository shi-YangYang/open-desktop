package main

import (
	_ "embed"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"spark-sharkode/Session"
)

//go:embed transfer.js
var transferScript []byte

// Bind every local host tool socket to one active pairing. The next connection
// (even to the same device) cannot inherit an outstanding file or permission.
type sideChannel struct {
	mu      sync.Mutex
	link    *session.Link
	id      string
	ws      *websocket.Conn
	options shareOptions
}

func (s *sideChannel) open(l *session.Link, opts shareOptions) {
	if !opts.Files {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ws != nil {
		s.ws.Close()
		s.ws = nil
	}
	s.link, s.id, s.options = l, uuid.NewString(), opts
}
func (s *sideChannel) current(l *session.Link) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.link != l {
		return ""
	}
	return s.id
}
func (s *sideChannel) stop(l *session.Link) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.link != l {
		return
	}
	if s.ws != nil {
		s.ws.Close()
	}
	s.link, s.ws, s.id = nil, nil, ""
}
func (s *sideChannel) deliver(l *session.Link, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.link != l || s.ws == nil {
		return
	}
	_ = s.ws.SetWriteDeadline(time.Now().Add(time.Second))
	if s.ws.WriteMessage(websocket.TextMessage, []byte(body)) != nil {
		s.ws.Close()
	}
}
func (p *panel) sideRoutes(mux *http.ServeMux, addr, route string) {
	mux.HandleFunc("GET "+route+"transfer.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(transferScript)
	})
	mux.HandleFunc("GET "+route+"side/{id}", p.signedIn(func(w http.ResponseWriter, r *http.Request) {
		ws, err := localSocket(addr, w, r)
		if err != nil {
			return
		}
		defer ws.Close()
		ws.SetReadLimit(65000)
		s := &p.side
		s.mu.Lock()
		l, opts, id := s.link, s.options, s.id
		if l == nil || s.ws != nil || id != r.PathValue("id") {
			s.mu.Unlock()
			return
		}
		s.ws = ws
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			same := s.ws == ws
			if same {
				s.ws = nil
			}
			s.mu.Unlock()
			if same {
				_ = sendAux(l, object{"type": "share", "files": false})
			}
		}()
		hello := object{"type": "share", "files": opts.Files}
		s.mu.Lock()
		_ = ws.SetWriteDeadline(time.Now().Add(time.Second))
		err = ws.WriteJSON(hello)
		s.mu.Unlock()
		if err != nil || sendAux(l, hello) != nil {
			return
		}
		for {
			k, data, e := ws.ReadMessage()
			if e != nil || k != websocket.TextMessage || s.current(l) != id {
				return
			}
			msg := parseAux(string(data))
			switch msg.Type {
			case "file":
				if !opts.Files {
					return
				}
			default:
				return
			}
			if l.Send("aux", string(data), nil) != nil {
				return
			}
		}
	}))
}
