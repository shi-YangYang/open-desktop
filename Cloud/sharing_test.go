package main

import (
	"net/http/httptest"
	"testing"
	"time"

	"spark-sharkode/Session/devicepolicy"
)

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
