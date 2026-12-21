package session

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestHeldLinkDoesNotRenewUntilResumed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := NewAccount()
		arm := approval{proof: "local", renewable: true, until: time.Now().Add(time.Hour), revoked: make(chan struct{})}
		a.arms = map[string]approval{"phone": arm}
		var posts atomic.Int32
		client := &http.Client{Transport: heartbeatStub(func(*http.Request) *http.Response {
			posts.Add(1)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{\"ttlMs\":86400000}"))}
		})}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		l := &Link{ctx: ctx, cancel: cancel, client: client, endpoint: "https://relay.example.invalid"}
		c := &connection{ctx: ctx, owner: l}
		r := &approvalRenewal{account: a, id: "phone", proof: arm.proof}
		go r.watch(c)
		synctest.Wait()
		end := a.approvalFor(r.id).until
		c.held.Store(true)
		time.Sleep(2 * renewEvery)
		synctest.Wait()
		if posts.Load() != 1 || !a.approvalFor(r.id).until.Equal(end) {
			t.Fatal("a paused link renewed its approval")
		}
		c.held.Store(false)
		time.Sleep(renewEvery)
		synctest.Wait()
		if posts.Load() != 2 || !a.approvalFor(r.id).until.After(end) {
			t.Fatal("heartbeat did not resume")
		}
	})
}

func TestPauseRequiresOptInAndFreshPresence(t *testing.T) {
	a := NewAccount()
	a.arms = map[string]approval{"phone": {proof: "local", renewable: true, until: time.Now().Add(time.Hour), revoked: make(chan struct{})}}
	l := &Link{ctx: t.Context(), host: true, events: make(chan *Event, 4)}
	c := &connection{ctx: t.Context(), owner: l}
	l.active.Store(c)
	a.SetDesktopLocked(true)
	if l.PauseForLock() {
		t.Fatal("unbound peer remained connected")
	}
	r := &approvalRenewal{account: a, id: "phone", proof: "local"}
	l.renewal.Store(r)
	if l.PauseForLock() {
		t.Fatal("old peer retained a link without negotiating support")
	}
	c.lockAware.Store(true)
	if !l.PauseForLock() || !l.PauseForLock() || len(l.events) != 1 || l.Next().Kind != "desktopPause" {
		t.Fatal("hold must be idempotent")
	}
	a.SetDesktopLocked(false)
	if wait, _ := r.resumeStatus(); !wait {
		t.Fatal("reopened before authority refresh")
	}
	a.desktopState = ""
	if _, ok := r.resumeStatus(); ok {
		t.Fatal("accepted an earlier lock cycle")
	}
	arm := a.arms["phone"]
	arm.confirmedCycle = a.desktopCycle
	a.arms["phone"] = arm
	if wait, ok := r.resumeStatus(); wait || !ok {
		t.Fatal("current confirmation ignored")
	}
	a.ClearApprovals()
	if _, ok := r.resumeStatus(); ok {
		t.Fatal("revoked peer resumed")
	}
}
