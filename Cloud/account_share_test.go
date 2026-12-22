package main

import (
	"encoding/json"
	"testing"
	"time"
)

func TestAccountClaimRequiresActiveOwner(t *testing.T) {
	now := time.Now()
	host, viewer := digest("host"), digest("viewer")
	g := &gateway{devices: make(map[string]*pairing)}
	g.login.policy.Enabled = true
	g.login.leases = map[[32]byte]*lease{
		host:   {device: host, account: digest("one"), expires: now.Add(time.Hour)},
		viewer: {device: viewer, account: digest("one"), expires: now.Add(time.Hour)},
	}
	inv := &numberedInvite{number: "123456789", index: "office", accountShare: true, lastPoll: now}
	room := &pairing{hostLogin: host, expiry: now.Add(time.Hour), invitation: inv}
	g.devices["office"] = room
	own := *g.login.leases[viewer]
	deny := func(reason string) {
		t.Helper()
		if _, status := g.claimAccount(viewer, inv.number, secret()); status == 200 || room.viewer != [32]byte{} {
			t.Fatal("unexpected approval:", reason)
		}
	}
	other := g.login.leases[viewer]
	other.account = digest("two")
	deny("same enterprise but different user")
	*other = own
	other.device = host
	deny("same installation")
	*other = own
	other.expires = now
	deny("signed out")
	*other = own
	g.login.leases[host].expires = now
	deny("host lease expired")
	g.login.leases[host].expires = now.Add(time.Hour)
	g.login.policy.Enabled = false
	deny("anonymous relay")
	g.login.policy.Enabled = true
	inv.accountShare = false
	deny("host did not opt in")
	inv.accountShare = true
	inv.lastPoll = now.Add(-onlineWindow)
	deny("host not polling")
	inv.lastPoll = now
	g.accessPolicy.BoundOnly = true
	deny("enrollment restricted")
	g.accessPolicy.BoundOnly = false
	g.registry.entries = map[string]*deviceEntry{"binding": {deviceRecord: deviceRecord{HostIndex: inv.index}, viewerDevice: viewer}}
	deny("bound viewer must keep binding permissions")
	g.registry.entries = nil
	delete(g.devices, "office")
	deny("stopped")
}

func TestAccountShareAndBoundCalls(t *testing.T) {
	for _, who := range []string{"granted", "another"} {
		t.Run(who, func(t *testing.T) {
			same := who == "granted"
			c := newLoginTest(t)
			c.enable()
			f := numberedViewer(t, c, who)
			row := func() deviceView {
				t.Helper()
				until := time.Now().Add(3 * time.Second)
				for {
					raw, err := f.viewer.Devices()
					var rows []deviceView
					if err != nil || json.Unmarshal([]byte(raw), &rows) != nil {
						t.Fatal("directory", err)
					}
					if len(rows) == 1 && rows[0].Sharing {
						return rows[0]
					}
					if time.Now().After(until) {
						t.Fatal("missing shared device")
					}
					time.Sleep(15 * time.Millisecond)
				}
			}
			host, err := f.host.OpenNamedShare(f.srv.URL, "0064", "", "Office")
			if err != nil {
				t.Fatal(err)
			}
			defer host.Close()
			number := host.DeviceNumber()
			pin := ""
			if same {
				if r := row(); !r.AccountJoin || r.NeedsPassword || r.CanReturn {
					t.Fatal("wrong account entry")
				}
			} else {
				if _, err = f.viewer.OpenNumber(number, ""); err == nil {
					t.Fatal("other user admitted without password")
				}
				if _, err = f.viewer.OpenViewer(host.Invite()); err == nil {
					t.Fatal("cross-account QR must ask for password")
				}
				pin = host.ConnectionPassword()
			}
			link, err := f.viewer.OpenNumber(number, pin)
			if err != nil {
				t.Fatal(err)
			}
			defer link.Close()
			next(t, host, "connected")
			next(t, link, "connected")
			if link.PairingID() != host.PairingID() {
				t.Fatal("wrong computer")
			}
			if _, err = f.viewer.OpenNumber(number, ""); err == nil {
				t.Fatal("double claim")
			}
			done := make(chan error, 1)
			go func() { done <- f.host.BindDevice(host, "Office") }()
			if err = f.viewer.BindDevice(link, "Phone"); err != nil {
				t.Fatal(err)
			}
			if err = <-done; err != nil {
				t.Fatal(err)
			}
			f.device = host.PairingID()
			if !same && f.host.AllowReconnect(host, "") == nil {
				t.Fatal("cross-account reusable approval")
			}
			link.Close()
			next(t, host, "offline")
			next(t, host, "ended")
			host.Close()
			offer, err := f.host.OpenNamedShare(f.srv.URL, "0064", "", "Office")
			if err != nil {
				t.Fatal(err)
			}
			defer offer.Close()
			if _, err = f.host.Devices(); err != nil {
				t.Fatal(err)
			}
			r := row()
			if r.ID != f.device || r.AccountJoin != same || r.NeedsPassword == same || r.OnlineSince == 0 {
				t.Fatal("wrong bound access mode")
			}
			if !same {
				for _, bad := range []string{"", "0063"} {
					call, err := f.viewer.RequestDeviceWithCode(f.device, bad)
					if err != nil {
						t.Fatal(err)
					}
					if l, err := call.AwaitConnection(); err == nil {
						l.Close()
						t.Fatal("unverified request")
					}
				}
				pin = offer.ConnectionPassword()
			}
			req, connected, _ := f.requestWithCode(pin)
			approved, err := f.host.OpenVerified(f.device, req)
			if err != nil {
				t.Fatal(err)
			}
			defer approved.Close()
			v := <-connected
			if v.err != nil {
				t.Fatal(v.err)
			}
			defer v.link.Close()
			next(t, approved, "connected")
			next(t, v.link, "connected")
			t.Log("selected active share, bound call preserved; same account:", same)
		})
	}
}
