package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestRelayShutdown(t *testing.T) {
	g, p, host, viewer := fixture(t)
	h := g.handler()
	srv := httptest.NewServer(h)
	defer srv.Close()
	join := func(role, token string) *websocket.Conn {
		path := "ws" + strings.TrimPrefix(srv.URL, "http") + "/v1/preview/" + p.id + "/" + p.session + "/" + role
		c, _, err := websocket.DefaultDialer.Dial(path, http.Header{"Authorization": {"Bearer " + token}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	a, b := join("host", host), join("viewer", viewer)
	if a.WriteMessage(websocket.BinaryMessage, []byte("fixture")) != nil {
		t.Fatal("test write")
	}
	b.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err := b.ReadMessage(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := g.shutdown(ctx, srv.Config); err != nil {
		t.Fatal(err)
	}
	for _, peer := range []*websocket.Conn{a, b} {
		peer.SetReadDeadline(time.Now().Add(time.Second))
		if _, _, err := peer.ReadMessage(); err == nil {
			t.Fatal("upgraded connection survived shutdown")
		}
	}
	if len(g.requests) != 0 || len(g.devices) != 0 {
		t.Fatal("unreleased room or request")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/health", nil))
	if w.Code != 503 {
		t.Fatal("draining gateway is still ready")
	}
}

func TestShutdownDeadline(t *testing.T) {
	g := newGateway(secret())
	started := make(chan struct{})
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(done)
	}))
	defer srv.Close()
	result := make(chan error, 1)
	go func() {
		resp, err := srv.Client().Get(srv.URL)
		if err == nil {
			resp.Body.Close()
			err = io.ErrUnexpectedEOF
		}
		result <- err
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("missing pending request")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := g.shutdown(ctx, srv.Config); !errors.Is(err, context.Canceled) {
		t.Fatal("expected forced close", err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("active request did not observe shutdown")
	}
	if err := <-result; err == io.ErrUnexpectedEOF {
		t.Fatal("forced shutdown looked successful")
	}
}
