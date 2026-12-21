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

func TestRollingApprovalClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := NewAccount()
		arm := approval{proof: "local", until: time.Now().Add(24 * time.Hour), renewable: true, revoked: make(chan struct{})}
		a.arms = map[string]approval{"phone": arm}
		var beats atomic.Int32
		client := &http.Client{Transport: heartbeatStub(func(req *http.Request) *http.Response {
			if req.URL.Path == "/v1/enroll/approval-heartbeat" {
				beats.Add(1)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ttlMs":86400000}`))}
		})}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		link := &Link{ctx: ctx, cancel: cancel, client: client, endpoint: "https://relay.example.invalid"}
		r := approvalRenewal{account: a, id: "phone", proof: arm.proof}
		connect := func() context.CancelFunc {
			live, stop := context.WithCancel(ctx)
			go r.watch(&connection{owner: link, ctx: live, cancel: stop})
			return stop
		}
		check := func(count int32, until time.Time) {
			t.Helper()
			synctest.Wait()
			if got := a.approvalFor("phone").until; beats.Load() != count || !got.Equal(until) {
				t.Fatalf("got %d heartbeats, deadline %v; want %d, %v", beats.Load(), got, count, until)
			}
		}

		time.Sleep(11 * time.Hour)
		go a.enforceApproval(link, "phone", arm)
		stop := connect()
		first := time.Now().Add(24 * time.Hour)
		check(1, first)
		time.Sleep(5*time.Minute - time.Millisecond)
		check(1, first)
		time.Sleep(time.Millisecond)
		check(2, first.Add(5*time.Minute))
		stop()
		time.Sleep(2 * time.Hour)
		check(2, first.Add(5*time.Minute))
		stop = connect()
		last := time.Now().Add(24 * time.Hour)
		check(3, last)
		stop()

		// Crossing the initial deadline must not close a renewed link.
		time.Sleep(time.Until(last) - time.Second)
		check(3, last)
		if ctx.Err() != nil {
			t.Fatal("old timer closed renewed link")
		}
		time.Sleep(time.Second)
		check(3, time.Time{})
		if ctx.Err() == nil {
			t.Fatal("approval did not close at its last deadline")
		}
	})
}

func TestApprovalLateReply(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := NewAccount()
		arm := approval{proof: "local", until: time.Now().Add(time.Second), renewable: true, revoked: make(chan struct{})}
		a.arms = map[string]approval{"phone": arm}
		r := approvalRenewal{account: a, id: "phone", proof: arm.proof}
		send := func(code int, beforeReply func()) {
			client := &http.Client{Transport: heartbeatStub(func(*http.Request) *http.Response {
				beforeReply()
				return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(`{"ttlMs":86400000}`))}
			})}
			r.heartbeat(&connection{ctx: t.Context(), owner: &Link{client: client, endpoint: "https://relay.example.invalid"}})
		}
		send(503, func() {})
		if a.approvalFor("phone") != arm {
			t.Fatal("failed heartbeat changed approval")
		}
		send(200, func() { time.Sleep(time.Second) })
		if a.approvalFor("phone").proof != "" {
			t.Fatal("response revived an expired grant")
		}
		arm.until, arm.revoked = time.Now().Add(time.Hour), make(chan struct{})
		a.arms["phone"] = arm
		send(200, a.ClearApprovals)
		if a.approvalFor("phone").proof != "" {
			t.Fatal("response revived a revoked grant")
		}
	})
}

func TestLockDoesNotExtendTheLocalDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := NewAccount()
		until := time.Now().Add(time.Minute)
		a.arms = map[string]approval{
			"paired":  {proof: "local", until: until, renewable: true, revoked: make(chan struct{})},
			"fixed":   {proof: "fixed", until: until, revoked: make(chan struct{})},
			"pending": {until: until, revoked: make(chan struct{})},
		}
		client := &http.Client{Transport: heartbeatStub(func(*http.Request) *http.Response {
			a.SetDesktopLocked(true)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ttlMs":86400000}`))}
		})}
		r := approvalRenewal{account: a, id: "paired", proof: "local"}
		r.heartbeat(&connection{ctx: t.Context(), owner: &Link{client: client, endpoint: "https://relay.example.invalid"}})
		if len(a.arms) != 1 || !a.arms["paired"].until.Equal(until) || a.approvalFor("paired").proof != "" {
			t.Fatal("a lock leaked a proof, kept a pending grant, or allowed a late renewal")
		}
		time.Sleep(time.Minute)
		a.SetDesktopLocked(true)
		a.SetDesktopLocked(false)
		if len(a.arms) != 0 {
			t.Fatal("expired approval survived the lock")
		}
	})
}
