package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"spark-sharkode/internal/relay"
)

func fixture(t testing.TB) (*gateway, *pairing, string, string) {
	g := newGateway(secret())
	host, viewer := secret(), secret()
	p := &pairing{id: fixtureID, session: fixtureID, host: digest(host), viewer: digest(viewer), done: make(chan struct{}), expiry: time.Now().Add(time.Hour)}
	p.timer = time.AfterFunc(time.Hour, func() { g.expire(p) })
	g.devices[p.id] = p
	t.Cleanup(func() { g.mu.Lock(); g.remove(p); g.mu.Unlock() })
	return g, p, host, viewer
}
func fixtureRoom(t testing.TB) (http.Handler, string, string) {
	g, _, h, v := fixture(t)
	return g.handler(), h, v
}

func previewHeaders(token string) http.Header {
	return http.Header{"Authorization": {"Bearer " + token}, "Sec-WebSocket-Protocol": {relay.Protocol}}
}

func TestPreviewRoomAndRevocation(t *testing.T) {
	g, p, hostToken, viewerToken := fixture(t)
	srv := httptest.NewServer(g.handler())
	defer srv.Close()
	base := "ws" + strings.TrimPrefix(srv.URL, "http") + "/v1/preview/" + fixtureID + "/" + fixtureID + "/"
	dial := func(role, token string, expected int) *websocket.Conn {
		t.Helper()
		c, r, err := websocket.DefaultDialer.Dial(base+role, previewHeaders(token))
		if r == nil || r.StatusCode != expected || expected == 101 && err != nil {
			t.Fatalf("%s: %v %v", role, err, r)
		}
		if c != nil {
			t.Cleanup(func() { c.Close() })
		}
		return c
	}
	// A viewer without the relay protocol must not claim a room, even
	// when a valid token is presented and the host is not yet connected.
	legacy, resp, err := websocket.DefaultDialer.Dial(base+"viewer", http.Header{"Authorization": {"Bearer " + viewerToken}})
	if legacy != nil || err == nil || resp == nil || resp.StatusCode != http.StatusGone {
		t.Fatalf("legacy viewer not rejected: %v %v", err, resp)
	}
	resp.Body.Close()
	dial("viewer", hostToken, 403)
	dial("host", viewerToken, 403)
	host := dial("host", hostToken, 101)
	viewer := dial("viewer", viewerToken, 101)
	if viewer.Subprotocol() != relay.Protocol {
		t.Fatal("relay protocol not selected")
	}
	for _, d := range [][2]*websocket.Conn{{host, viewer}, {viewer, host}} {
		if err := d[0].WriteMessage(websocket.BinaryMessage, []byte("encrypted fixture")); err != nil {
			t.Fatal(err)
		}
		d[1].SetReadDeadline(time.Now().Add(2 * time.Second))
		k, data, err := d[1].ReadMessage()
		if err != nil || k != websocket.BinaryMessage || string(data) != "encrypted fixture" {
			t.Fatal(err)
		}
	}
	dial("viewer", viewerToken, 409)
	// Do not wait for an entire IDR to arrive before forwarding the first fragment.
	payload := bytes.Repeat([]byte("opaque01"), 32768)
	writer, err := host.NextWriter(websocket.BinaryMessage)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = writer.Write(payload[:65536]); err != nil {
		t.Fatal(err)
	}
	viewer.SetReadDeadline(time.Now().Add(2 * time.Second))
	kind, reader, err := viewer.NextReader()
	if err != nil || kind != websocket.BinaryMessage {
		t.Fatal("blocked on full frame", err)
	}
	prefix := make([]byte, 4096)
	if _, err = io.ReadFull(reader, prefix); err != nil {
		t.Fatal(err)
	}
	if _, err = writer.Write(payload[65536:]); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	rest, err := io.ReadAll(reader)
	if err != nil || !bytes.Equal(append(prefix, rest...), payload) {
		t.Fatal("corrupt relay", err)
	}
	g.mu.Lock()
	g.remove(p)
	g.mu.Unlock()
	for _, c := range []*websocket.Conn{host, viewer} {
		c.SetReadDeadline(time.Now().Add(time.Second))
		if _, _, err := c.ReadMessage(); err == nil || strings.Contains(err.Error(), "timeout") {
			t.Fatalf("revocation: %v", err)
		}
	}
	dial("viewer", viewerToken, 401)
}
