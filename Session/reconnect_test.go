package session

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gorilla/websocket"
)

func TestOfflineBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var polls atomic.Int32
		old := httpClient
		defer func() { httpClient = old }()
		httpClient = &http.Client{Transport: heartbeatStub(func(r *http.Request) *http.Response {
			polls.Add(1)
			return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(""))}
		})}
		l := start("https://relay.example.invalid", grant{}, [32]byte{}, "invite", true)
		defer l.cancel()
		if value, seconds := l.Invite(), l.InviteSeconds(); value != "invite" || seconds != 300 {
			t.Fatal("missing countdown")
		}
		time.Sleep(299 * time.Second)
		if seconds := l.InviteSeconds(); seconds != 1 {
			t.Fatal("countdown did not follow the original deadline")
		}
		time.Sleep(2 * time.Second)
		if l.Invite() != "" {
			t.Fatal("expired invite is still copyable")
		}
		synctest.Wait()
		if n := polls.Load(); n < 35 || n > 42 {
			t.Fatalf("unexpected attempts: %d", n)
		}
		if e := l.Next(); e == nil || e.Kind != "offline" {
			t.Fatal("missing offline state")
		}
		if e := l.Next(); e == nil || e.Kind != "ended" || e.Body != expired.Error() {
			t.Fatalf("duplicate offline event or no expiry: %v", e)
		}
		if l.Next() != nil || l.Next() != nil {
			t.Fatal("events after termination")
		}
	})
}

func TestCancelDuringHandshake(t *testing.T) {
	pending := make(chan struct{})
	release := make(chan struct{})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{}
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		if _, _, err = c.ReadMessage(); err == nil {
			close(pending)
			<-release
		}
	}))
	defer srv.Close()
	defer close(release)
	old := websocket.DefaultDialer
	d := *old
	d.TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	websocket.DefaultDialer = &d
	defer func() { websocket.DefaultDialer = old }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		l := &Link{endpoint: srv.URL, grant: grant{Device: "device", Session: "session"}}
		_, err := l.dial(ctx)
		result <- err
	}()
	select {
	case <-pending:
	case err := <-result:
		t.Fatal("expected a pending handshake", err)
	case <-time.After(3 * time.Second):
		t.Fatal("no handshake")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected result: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancel left the peer handshake pending")
	}
}

func TestLegacyEmptyWindowList(t *testing.T) {
	// The primary display is implicit. On a Windows desktop with no
	// other targets a legacy peer emitted null instead of an array.
	c := &connection{ctx: context.Background(), owner: &Link{events: make(chan *Event, 1)}}
	for _, body := range []string{"null", "[]", `[{"id":"display-2"}]`} {
		if err := c.handle(&Event{Kind: "targets", Body: body}, false); err != nil {
			t.Fatal(err)
		}
		got := <-c.owner.events
		if body == "null" {
			body = "[]"
		}
		if got.Kind != "targets" || got.Body != body {
			t.Fatal(got)
		}
	}
}
