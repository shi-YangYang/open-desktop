package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"spark-sharkode/Session"
)

func TestDeviceDisconnectRequiresFreshCode(t *testing.T) {
	f := pairWithReconnect(t, true)
	row := func(account *session.Account) deviceView {
		t.Helper()
		raw, err := account.Devices()
		var list []deviceView
		if err != nil || json.Unmarshal([]byte(raw), &list) != nil || len(list) != 1 || list[0].ID != f.device {
			t.Fatal("binding missing", err)
		}
		return list[0]
	}
	req, done, _ := f.request()
	host, err := f.host.OpenAuthorized(f.device, req)
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	remote := <-done
	if remote.err != nil {
		t.Fatal(remote.err)
	}
	defer remote.link.Close()
	next(t, host, "connected")
	next(t, remote.link, "connected")
	if r := row(f.viewer); !r.Connected || !r.CanReturn || r.NeedsCode {
		t.Fatal("unexpected live status")
	}
	if err := f.viewer.DisconnectDevice(f.device); err != nil {
		t.Fatal(err)
	}
	next(t, host, "offline")
	next(t, host, "ended")
	for _, a := range []*session.Account{f.host, f.viewer} {
		if r := row(a); r.Connected || r.CanReturn || !r.NeedsCode || r.TrustedUntil != 0 {
			t.Fatal("old time window survived disconnect")
		}
	}
	if _, err := f.viewer.DeviceCode(f.device); err == nil {
		t.Fatal("viewer issued its own code")
	}
	if err := f.host.AuthorizeDevice(f.device, 24); err == nil {
		t.Fatal("restarted window without a verified connection")
	}
	call, err := f.viewer.RequestDevice(f.device)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = call.AwaitConnection(); err == nil || !strings.Contains(err.Error(), "验证码") {
		t.Fatal("expected a device code", err)
	}
	if row(f.host).Request != "" {
		t.Fatal("missing code produced a host prompt")
	}
	code, err := f.host.DeviceCode(f.device)
	if err != nil || len(code) != 8 {
		t.Fatal("issue device code", err)
	}
	req, done, _ = f.requestWithCode(code)
	if r := row(f.host); !r.Verified || r.CanReturn {
		t.Fatal("verification itself must not start a window")
	}
	verified, err := f.host.OpenVerified(f.device, req)
	if err != nil {
		t.Fatal(err)
	}
	defer verified.Close()
	v := <-done
	if v.err != nil {
		t.Fatal(v.err)
	}
	defer v.link.Close()
	next(t, verified, "connected")
	next(t, v.link, "connected")
	if err = f.host.AllowReconnect(verified, ""); err != nil {
		t.Fatal(err)
	}
	if r := row(f.host); !r.CanReturn || r.NeedsCode || r.TrustedUntil < time.Now().Add(24*time.Hour-time.Minute).Unix() {
		t.Fatal("verified link did not start a new 24-hour window")
	}
}

func TestDeviceCodeLifetime(t *testing.T) {
	now := time.Now()
	login := digest("test host")
	code := deviceCode{digest: digest("00123456"), host: login, until: now.Add(5 * time.Minute), left: 3}
	expired, locked := code, code
	if _, ok := expired.consume("00123456", expired.until); ok {
		t.Fatal("expired code accepted")
	}
	for range 3 {
		if _, ok := locked.consume("00000000", now); ok {
			t.Fatal("incorrect code accepted")
		}
	}
	if _, ok := locked.consume("00123456", now); ok {
		t.Fatal("attempt limit ignored")
	}
	if got, ok := code.consume("00123456", now); !ok || got != login {
		t.Fatal("lost issuing host")
	}
	if _, ok := code.consume("00123456", now); ok {
		t.Fatal("code reused")
	}
}

func TestDeviceDisconnectOnlySelectedBinding(t *testing.T) {
	g := newGateway(secret())
	now := time.Now()
	arm := unattended{until: now.Add(24 * time.Hour), renewable: true, present: true}
	a := &deviceEntry{deviceRecord: deviceRecord{ID: "phone"}, arm: arm, codeRequired: true}
	b := &deviceEntry{deviceRecord: deviceRecord{ID: "laptop"}, arm: arm, codeRequired: true}
	g.registry.entries = map[string]*deviceEntry{a.ID: a, b.ID: b}
	status, _ := g.deviceCall(t.Context(), "disconnect", deviceInput{}, deviceCaller{side: hostSide}, a, now)
	if status != 204 || a.canReturn(now) || !a.codeRequired || !b.canReturn(now) || len(g.registry.entries) != 2 {
		t.Fatal("disconnect changed another device or removed a binding")
	}
	if b.canReturn(arm.until) {
		t.Fatal("window did not expire at its deadline")
	}
}

func TestLockOnlySuspendsAnExistingWindow(t *testing.T) {
	f := pairWithReconnect(t, true)
	read := func(a *session.Account) deviceView {
		t.Helper()
		raw, err := a.Devices()
		var rows []deviceView
		if err != nil || json.Unmarshal([]byte(raw), &rows) != nil || len(rows) != 1 {
			t.Fatal("missing binding", err)
		}
		return rows[0]
	}
	deadline := read(f.host).TrustedUntil
	if deadline == 0 {
		t.Fatal("missing initial approval")
	}
	req, pending, _ := f.request()
	f.host.SetDesktopLocked(true)
	if _, err := f.host.OpenAuthorized(f.device, req); err == nil {
		t.Fatal("used a proof while locked")
	}
	if r := read(f.host); r.TrustedUntil != 0 || r.Request != "" {
		t.Fatal("locked host advertised access")
	}
	if reply := <-pending; reply.err == nil {
		t.Fatal("queued request survived the lock")
	}
	if r := read(f.viewer); !r.HostLocked || r.CanReturn || r.NeedsCode {
		t.Fatal("viewer should wait for OS authentication, not enter a pairing code")
	}
	call, err := f.viewer.RequestDevice(f.device)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := call.AwaitConnection(); err == nil || !strings.Contains(err.Error(), "锁屏") {
		t.Fatal("request was not rejected at the relay", err)
	}
	f.host.SetDesktopLocked(false)
	if r := read(f.host); r.TrustedUntil != deadline || r.Request != "" {
		t.Fatal("unlock renewed the deadline or replayed a request")
	}
	if r := read(f.viewer); r.HostLocked || !r.CanReturn || r.NeedsCode {
		t.Fatal("existing approval unavailable after unlock")
	}
	req, done, _ := f.request()
	host, err := f.host.OpenAuthorized(f.device, req)
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	peer := <-done
	if peer.err != nil {
		t.Fatal(peer.err)
	}
	defer peer.link.Close()
	next(t, host, "connected")
	next(t, peer.link, "connected")
	if host.ReconnectDisplay() != "virtual-office" {
		t.Fatal("display scope changed")
	}
}

func TestLockBetweenPollsAndRevokeWhileLocked(t *testing.T) {
	f := pairWithReconnect(t, true)
	req, done, _ := f.request()
	f.host.SetDesktopLocked(true)
	f.host.SetDesktopLocked(false)
	if _, err := f.host.OpenAuthorized(f.device, req); err == nil {
		t.Fatal("previous request was accepted before presence refresh")
	}
	if _, err := f.host.Devices(); err != nil {
		t.Fatal(err)
	}
	if reply := <-done; reply.err == nil {
		t.Fatal("old request survived a rapid lock/unlock")
	}
	f.host.SetDesktopLocked(true)
	if _, err := f.host.Devices(); err != nil {
		t.Fatal(err)
	}
	if err := f.viewer.DisconnectDevice(f.device); err != nil {
		t.Fatal(err)
	}
	f.host.SetDesktopLocked(false)
	if _, err := f.host.Devices(); err != nil {
		t.Fatal(err)
	}
	raw, err := f.viewer.Devices()
	var rows []deviceView
	if err != nil || json.Unmarshal([]byte(raw), &rows) != nil || len(rows) != 1 ||
		rows[0].HostLocked || rows[0].CanReturn || !rows[0].NeedsCode {
		t.Fatal("unlock restored revoked access", err)
	}
}
