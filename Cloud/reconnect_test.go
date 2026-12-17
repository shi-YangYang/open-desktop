package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func claimFixture(t *testing.T) (*gateway, *pairing) {
	t.Helper()
	owner := secret()
	g := newGateway(owner)
	req := httptest.NewRequest("POST", "/v1/enroll/start", nil)
	req.Header.Set("Authorization", "Bearer "+owner)
	out := httptest.NewRecorder()
	g.begin(out, req)
	var invite struct{ Device, Claim string }
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &invite) != nil {
		t.Fatal("invitation")
	}
	out = httptest.NewRecorder()
	g.claim(out, httptest.NewRequest("POST", "/v1/enroll/claim", strings.NewReader(`{"device":"`+invite.Device+`","secret":"`+invite.Claim+`"}`)))
	if out.Code != 200 {
		t.Fatal("claim")
	}
	return g, g.devices[invite.Device]
}

func TestAbandonedGrant(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, p := claimFixture(t)
		time.Sleep(4 * time.Minute)
		g.mu.Lock()
		p.room = &liveRoom{done: make(chan struct{})}
		g.detach(p, p.room)
		g.mu.Unlock()
		time.Sleep(time.Minute + time.Second)
		synctest.Wait()
		rows, _, _ := g.sessionSnapshot()
		if len(rows) != 0 {
			t.Fatal("one-sided retries restarted the first-join deadline")
		}
	})
}

func TestRejoinCap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, p := claimFixture(t)
		end := p.expiry
		join := func() {
			g.mu.Lock()
			defer g.mu.Unlock()
			p.joined()
			p.room = &liveRoom{done: make(chan struct{})}
		}
		drop := func() {
			g.mu.Lock()
			defer g.mu.Unlock()
			g.detach(p, p.room)
		}
		join()
		time.Sleep(20 * time.Minute)
		drop()
		rows, _, _ := g.sessionSnapshot()
		if len(rows) != 1 || rows[0].State != "reconnecting" || time.Until(rows[0].Expires) != 5*time.Minute {
			t.Fatal("missing grace deadline")
		}
		time.Sleep(4 * time.Minute)
		join()
		time.Sleep(time.Until(end) - time.Minute)
		drop()
		rows, _, _ = g.sessionSnapshot()
		if len(rows) != 1 || rows[0].Reconnects != 1 || !rows[0].Expires.Equal(end) {
			t.Fatal("short reconnect did not preserve the original eight-hour cap")
		}
		time.Sleep(61 * time.Second)
		synctest.Wait()
		rows, _, _ = g.sessionSnapshot()
		if len(rows) != 0 {
			t.Fatal("absolute deadline did not end the grant")
		}
	})
}
