package main

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestRollingApprovalOnReconnect(t *testing.T) {
	f := pairWithReconnect(t, true)
	g, id := f.g, f.device
	// Put the grant near its deadline. A presence poll and a pending
	// request must not count as using the remote desktop.
	shorten := func() time.Time {
		g.registry.mu.Lock()
		defer g.registry.mu.Unlock()
		until := time.Now().Add(time.Minute)
		g.registry.entries[id].arm.until = until
		return until
	}
	deadline := func() time.Time {
		g.registry.mu.Lock()
		defer g.registry.mu.Unlock()
		return g.registry.entries[id].arm.until
	}
	if left := time.Until(deadline()); left < 23*time.Hour+59*time.Minute || left > 24*time.Hour {
		t.Fatalf("initial pairing did not start a 24-hour window: %v", left)
	}
	short := shorten()
	req, done, _ := f.request()
	if !deadline().Equal(short) {
		t.Fatal("pending request extended approval")
	}
	host, err := f.host.OpenAuthorized(id, req)
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	if host.ReconnectDisplay() != "virtual-office" {
		t.Fatal("reconnect lost display restriction")
	}
	viewer := <-done
	if viewer.err != nil {
		t.Fatal(viewer.err)
	}
	defer viewer.link.Close()

	connected := func() *pairing {
		t.Helper()
		next(t, host, "connected")
		next(t, viewer.link, "connected")
		for limit := time.Now().Add(2 * time.Second); time.Until(deadline()) < 23*time.Hour+59*time.Minute; {
			if time.Now().After(limit) {
				t.Fatal("verified connection did not renew")
			}
			time.Sleep(10 * time.Millisecond)
		}
		if time.Until(deadline()) > 24*time.Hour {
			t.Fatal("renewal accumulated time")
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		for _, p := range g.devices {
			if p.binding == id && p.automatic && p.room != nil && p.expiry.Equal(p.created.Add(8*time.Hour)) {
				return p
			}
		}
		t.Fatal("session did not preserve its original eight-hour cap")
		return nil
	}
	p := connected()
	shorten()
	g.mu.Lock()
	g.detach(p, p.room)
	g.mu.Unlock()
	next(t, host, "offline")
	next(t, viewer.link, "offline")
	if connected() != p {
		t.Fatal("reconnect replaced the room")
	}
}

func TestApprovalOnAttendedConnection(t *testing.T) {
	f := pairDevices(t)
	req, done, _ := f.request()
	host, err := f.host.AnswerDevice(f.device, req, true)
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	viewer := <-done
	if viewer.err != nil {
		t.Fatal(viewer.err)
	}
	defer viewer.link.Close()
	next(t, host, "connected")
	next(t, viewer.link, "connected")
	if err := f.host.AllowReconnect(host, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.host.AuthorizeDevice(f.device, 0); err != nil {
		t.Fatal(err)
	}
	if f.host.AllowReconnect(host, "") == nil {
		t.Fatal("same connection recreated revoked permission")
	}
}

func TestApprovalRequiresCurrentGrant(t *testing.T) {
	g := newGateway(secret())
	e := &deviceEntry{deviceRecord: deviceRecord{ID: "bound", Scope: g.scope()}}
	g.registry.entries = map[string]*deviceEntry{e.ID: e}
	host, proof := secret(), secret()
	now := time.Now()
	p := &pairing{
		id: "live", binding: e.ID, automatic: true, approvalProof: digest(proof),
		host: digest(host), created: now, expiry: now.Add(8 * time.Hour),
		room: &liveRoom{peers: [2]*websocket.Conn{{}, {}}},
	}
	g.devices[p.id] = p
	r := httptest.NewRequest("POST", "/v1/enroll/approval-heartbeat", nil)
	r.Header.Set("Authorization", "Bearer "+host)
	in := enrollment{Device: p.id, Secret: proof}
	for _, hours := range []int{1, 8, 24} {
		// A legacy 24-hour grant has no opt-in. Shorter grants are always fixed.
		caller := deviceCaller{side: hostSide, rolling: hours != 24}
		status, _ := g.armDevice(e, caller, deviceInput{Hours: hours, Token: proof}, now)
		if status != 204 || e.arm.renewable || g.renewApproval(r, in) {
			t.Fatalf("fixed %dh approval became renewable", hours)
		}
	}
	e.arm.renewable = true
	e.arm.until = now
	if g.renewApproval(r, in) {
		t.Fatal("expired approval renewed")
	}
	e.arm.until = now.Add(time.Hour)
	p.approvalProof = digest(secret())
	if g.renewApproval(r, in) {
		t.Fatal("old room extended a replacement approval")
	}
	p.approvalProof = e.arm.proof
	p.room.peers[0] = nil
	if g.renewApproval(r, in) {
		t.Fatal("one-sided connection renewed")
	}
}
