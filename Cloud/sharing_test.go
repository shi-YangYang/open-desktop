package main

import (
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"spark-sharkode/Session/devicepolicy"
)

// An account with one sharing computer should not pay for full directory
// rows belonging to everyone else on the relay.
func BenchmarkPresence(b *testing.B) {
	for _, rooms := range []int{1, 64} {
		b.Run(strconv.Itoa(rooms)+"-shares", func(b *testing.B) {
			now := time.Now()
			g := newGateway("benchmark")
			g.login.policy.Enabled = true
			me := digest("viewer")
			g.login.leases[me] = &lease{device: me, account: me, expires: now.Add(time.Hour)}
			for i := range rooms {
				number := strconv.Itoa(100000000 + i)
				host := digest(number)
				account := host
				if i == 0 {
					account = me
				}
				g.login.leases[host] = &lease{device: host, account: account, expires: now.Add(time.Hour)}
				g.devices[number] = &pairing{hostLogin: host, expiry: now.Add(time.Hour),
					invitation: &numberedInvite{number: number, name: "Mac", lastPoll: now, accountShare: true}}
			}
			req := httptest.NewRequest("POST", "/v1/enroll/presence", nil)
			req.Header.Set("X-Spark-Session", "viewer")
			req.Header.Set(devicepolicy.ShareListHeader, "1")
			b.ReportAllocs()
			for b.Loop() {
				status, result := g.deviceOp(req, "presence", deviceInput{})
				if status != 200 || len(result.([]deviceView)) != 1 {
					b.Fatal("unexpected visible computers", status)
				}
			}
		})
	}
}

func TestPresenceDiscoversOnlyMyWaitingComputers(t *testing.T) {
	now := time.Now()
	g := gateway{devices: make(map[string]*pairing)}
	g.login.policy.Enabled = true
	g.login.leases = make(map[[32]byte]*lease)
	add := func(device, account, number string) *pairing {
		login := digest(device)
		g.login.leases[login] = &lease{account: digest(account), device: login, expires: now.Add(time.Hour)}
		p := &pairing{hostLogin: login, expiry: now.Add(time.Hour),
			invitation: &numberedInvite{number: number, name: device, lastPoll: now}}
		g.devices[device] = p
		return p
	}
	add("local", "me", "100000001")
	add("office", "me", "100000002")
	add("home", "me", "100000003")
	add("elsewhere", "someone else", "100000004")
	add("stale", "me", "100000005").invitation.lastPoll = now.Add(-onlineWindow)
	add("expired", "me", "100000006").expiry = now
	add("claimed", "me", "100000007").viewer = digest("viewer")

	req := httptest.NewRequest("POST", "/v1/enroll/presence", nil)
	req.Header.Set("X-Spark-Session", "local")
	list := func() []deviceView {
		t.Helper()
		status, result := g.deviceOp(req, "presence", deviceInput{})
		if status != 200 {
			t.Fatalf("presence status %d", status)
		}
		return result.([]deviceView)
	}
	if len(list()) != 0 {
		t.Fatal("legacy client received unpaired devices")
	}
	req.Header.Set(devicepolicy.ShareListHeader, "1")
	rows := list()
	if len(rows) != 2 || rows[0].Host != "office" || rows[1].Host != "home" {
		t.Fatalf("unexpected available computers: %+v", rows)
	}
	for _, row := range rows {
		if row.Role != "share" || !row.Sharing || !row.HostOnline || row.ID != "" || row.Rights.Enabled || row.CanReturn {
			t.Fatal("discovering a computer must not create a binding or grant access")
		}
	}
	g.accessPolicy.BoundOnly = true
	if len(list()) != 0 {
		t.Fatal("bound-only policy advertised unpaired computers")
	}
}

func TestSharedComputerKeepsExistingBinding(t *testing.T) {
	const number = "100000001"
	bound := deviceView{ID: "known", Number: number, Role: "viewer", Rights: devicepolicy.Default(), NeedsCode: true}
	for _, state := range []string{"available", "disabled", "locked", "connected"} {
		row := bound
		row.Rights.Enabled = state != "disabled"
		row.HostLocked = state == "locked"
		row.Connected = state == "connected"
		got := mergeShares([]deviceView{row}, map[string]deviceView{number: {Role: "share", Number: number}})
		if len(got) != 1 || got[0].ID != bound.ID || !got[0].NeedsCode || got[0].Sharing != (state == "available") {
			t.Fatalf("%s: unexpected merged device %+v", state, got)
		}
	}
}
