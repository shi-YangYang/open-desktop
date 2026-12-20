package desktop

import (
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
	"spark-sharkode/Session"
)

func TestViewerLocalOriginAndAccount(t *testing.T) {
	relay := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/auth/policy" {
			t.Error("invalid invitation must not be sent")
			w.WriteHeader(403)
			return
		}
		io.WriteString(w, `{"enabled":false}`)
	}))
	defer relay.Close()
	old := http.DefaultTransport
	http.DefaultTransport = relay.Client().Transport
	defer func() { http.DefaultTransport = old }()
	local := httptest.NewUnstartedServer(nil)
	p := &panel{}
	p.commands()
	local.Config.Handler = p.streams(local.Listener.Addr().String(), "/local/", "tauri://localhost")
	defer p.account.Close()
	local.Start()
	defer local.Close()
	connect := func(origin string, want int) *websocket.Conn {
		t.Helper()
		c, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(local.URL, "http")+"/local/viewer", http.Header{"Origin": {origin}})
		if resp == nil || resp.StatusCode != want {
			t.Fatalf("socket: %v, %v", resp, err)
		}
		resp.Body.Close()
		return c
	}
	connect("tauri://localhost", 401)
	if a := p.accountState("connect", relay.URL); a.Phase != "ready" {
		t.Fatal(a.Error)
	}
	connect("https://foreign.invalid", 403)
	c := connect("tauri://localhost", 101)
	defer c.Close()
	_ = c.WriteJSON(object{"link": "invalid"})
	var reply struct{ Kind, Body string }
	if err := c.ReadJSON(&reply); err != nil || reply.Kind != "ended" || reply.Body == "" {
		t.Fatal(err, reply)
	}
}

func TestViewerBridgeKeepsFrameBytesAndRoute(t *testing.T) {
	data := bytes.Repeat([]byte{0, 0, 1, 255}, 100000)
	const body = `{"codec":"avc"}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, e := localSocket("http://"+r.Host, w, r)
		if e != nil {
			return
		}
		defer c.Close()
		for _, kind := range []string{"frame", "directFrame"} {
			if err := sendViewerEvent(c, &session.Event{Kind: kind, Body: body, Data: data}, kind == "frame"); err != nil {
				t.Error(err)
			}
		}
	}))
	defer s.Close()
	c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(s.URL, "http"), http.Header{"Origin": {s.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for i := range 2 {
		k, b, e := c.ReadMessage()
		if e != nil || k != websocket.BinaryMessage || len(b) != 5+len(body)+len(data) || b[0] != byte(i) || int(binary.BigEndian.Uint32(b[1:])) != len(body) || string(b[5:5+len(body)]) != body || !bytes.Equal(b[5+len(body):], data) {
			t.Fatalf("frame %d: %v", i, e)
		}
	}
}
