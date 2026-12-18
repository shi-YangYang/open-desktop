package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"spark-sharkode/Session"
)

func next(t *testing.T, l *session.Link, want string) *session.Event {
	t.Helper()
	ch := make(chan *session.Event, 1)
	go func() { ch <- l.Next() }()
	select {
	case e := <-ch:
		if e == nil {
			t.Fatalf("connection ended waiting for %s", want)
		}
		if e.Kind != want {
			t.Fatalf("received %s instead of %s", e.Kind, want)
		}
		return e
	case <-time.After(6 * time.Second):
		t.Fatalf("timed out waiting for %s", want)
	}
	return nil
}

func TestNativeSession(t *testing.T) {
	owner := secret()
	g := newGateway(owner)
	srv := httptest.NewTLSServer(g.handler())
	defer srv.Close()
	// Use the loopback certificate authority, not a disabled TLS verifier. This
	// package's tests run serially; no production certificate or device is used.
	tr := srv.Client().Transport.(*http.Transport)
	http.DefaultTransport = tr
	dialer := *websocket.DefaultDialer
	dialer.TLSClientConfig = tr.TLSClientConfig.Clone()
	websocket.DefaultDialer = &dialer
	if _, err := session.OpenHost(srv.URL, secret()); err == nil {
		t.Fatal("owner credential not required")
	}
	if _, err := session.OpenHost("http://127.0.0.1", owner); err == nil {
		t.Fatal("plain HTTP")
	}
	for _, relayOnly := range []bool{true, false} {
		mode := "WebRTC"
		if relayOnly {
			mode = "relay"
		}
		t.Run(mode, func(t *testing.T) {
			host, err := session.OpenHost(srv.URL, owner)
			if err != nil {
				t.Fatal(err)
			}
			defer host.Close()
			link := host.Invite()
			if !strings.HasPrefix(link, "spark-sharkode://") || strings.Contains(link, owner) {
				t.Fatal("bad pairing link")
			}
			viewer, err := session.OpenViewer(link, relayOnly)
			if err != nil {
				t.Fatal(err)
			}
			defer viewer.Close()
			if _, err = session.OpenViewer(link, relayOnly); err == nil {
				t.Fatal("one-time pairing reused")
			}
			next(t, host, "connected")
			next(t, viewer, "connected")
			if host.Invite() != "" {
				t.Fatal("already claimed invitation remained visible")
			}
			send := func(l *session.Link, k, b string, d []byte) {
				t.Helper()
				if err := l.Send(k, b, d); err != nil {
					t.Fatal(k, err)
				}
			}
			send(viewer, "select", "$main-display", nil)
			if next(t, host, "select").Body != "$main-display" {
				t.Fatal("target changed")
			}
			// No desktop permissions required: a reproducible 1280x720 fixture.
			frame := image.NewGray(image.Rect(0, 0, 1280, 720))
			for i := range frame.Pix {
				frame.Pix[i] = uint8(i*29 ^ (i >> 8))
			}
			var encoded bytes.Buffer
			if err = jpeg.Encode(&encoded, frame, &jpeg.Options{Quality: 60}); err != nil {
				t.Fatal(err)
			}
			id, instance := uuid.NewString(), uuid.NewString()
			meta, _ := json.Marshal(map[string]any{"id": id, "source": "$main-display", "instance": instance, "codec": "jpeg", "sampledAt": 1.0})
			expected := "frame"
			if !relayOnly {
				until := time.Now().Add(8 * time.Second)
				for (!host.Direct() || !viewer.Direct()) && time.Now().Before(until) {
					time.Sleep(20 * time.Millisecond)
				}
				if !host.Direct() || !viewer.Direct() {
					t.Fatal("no direct transport")
				}
				expected = "directFrame"
			}
			send(host, "frame", string(meta), encoded.Bytes())
			got := next(t, viewer, expected)
			if got.Body != string(meta) || !bytes.Equal(got.Data, encoded.Bytes()) {
				t.Fatal("picture changed")
			}
			imageOut, err := jpeg.Decode(bytes.NewReader(got.Data))
			if err != nil || imageOut.Bounds() != frame.Bounds() {
				t.Fatal("JPEG output", err)
			}
			send(viewer, "shown", strings.ToUpper(id), nil)
			action := `{"gesture":{"click":{"_0":0.25,"_1":0.5}}}`
			send(viewer, "action", action, nil)
			if next(t, host, "action").Body != action {
				t.Fatal("control mismatch")
			}
			send(host, "receipt", `{"id":"fixture"}`, nil)
			next(t, viewer, "receipt")
			send(viewer, "list", session.DesktopExtensions, nil)
			next(t, host, "list")
			send(host, "aux", `{"type":"hello","tune":true}`, nil)
			next(t, viewer, "aux")
			var first, second struct{ RTT, FPS, Kbps int }
			if json.Unmarshal([]byte(next(t, viewer, "stats").Body), &first) != nil || first.Kbps <= 0 {
				t.Fatal("no received bytes")
			}
			if json.Unmarshal([]byte(next(t, viewer, "stats").Body), &second) != nil || second.RTT < 0 {
				t.Fatal("no round trip", second)
			}
			send(viewer, "suspend", "", nil)
			next(t, host, "suspend")
			send(viewer, "select", "$main-display", nil)
			next(t, host, "select")
			t.Logf("video rate %d kbps, observed interactive RTT %dms", first.Kbps, second.RTT)
			t.Logf("1280x720 JPEG: %d bytes intact, decoded, frame ACK and mock control receipt", len(got.Data))
			if relayOnly {
				g.mu.Lock()
				for _, p := range g.devices {
					if p.room != nil {
						g.detach(p, p.room)
					}
				}
				g.mu.Unlock()
				next(t, host, "offline")
				next(t, viewer, "offline")
				next(t, host, "connected")
				next(t, viewer, "connected")
				send(viewer, "list", "", nil)
				next(t, host, "list")
				t.Log("reconnected using same grant after forced transport loss")

				// A capture failure can arrive before the last frame is acknowledged.
				// Pausing must release its budget, not trigger a five-second reconnect.
				send(viewer, "select", "window", nil)
				next(t, host, "select")
				send(host, "frame", string(meta), encoded.Bytes())
				next(t, viewer, "frame")
				send(host, "problem", "window closed", nil)
				next(t, viewer, "problem")
				if !host.WantsFrame() || !host.NeedsKeyframe() {
					t.Fatal("old capture still reserves the picture budget")
				}
				late := bytes.Replace(meta, []byte(`"sampledAt":1`), []byte(`"sampledAt":2`), 1)
				send(host, "frame", string(late), encoded.Bytes())
				send(host, "targets", "[]", nil)
				next(t, viewer, "targets") // not the late frame
				send(viewer, "select", "window", nil)
				next(t, host, "select")
				send(host, "frame", string(late), encoded.Bytes())
				next(t, viewer, "frame")
				t.Log("late picture ignored until explicit reselection")
			}
			viewer.Close()
			next(t, host, "offline")
			next(t, host, "ended")
			t.Log("explicit disconnect revoked session")
		})
	}
}
