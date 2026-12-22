package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"spark-sharkode/Session"
	"spark-sharkode/internal/paircode"
)

func numberedClients(t *testing.T, c *loginTest) *deviceFixture {
	t.Helper()
	return numberedViewer(t, c, "granted")
}

func numberedViewer(t *testing.T, c *loginTest, viewerCode string) *deviceFixture {
	f := &deviceFixture{t: t, g: c.g, owner: c.owner, srv: httptest.NewTLSServer(c.h), host: session.NewAccount(), viewer: session.NewAccount(), hv: testLoginStore{}, vv: testLoginStore{}}
	before, dialer := http.DefaultTransport, websocket.DefaultDialer
	http.DefaultTransport = f.srv.Client().Transport
	ws := *dialer
	ws.TLSClientConfig = f.srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	websocket.DefaultDialer = &ws
	t.Cleanup(func() {
		f.host.Close()
		f.viewer.Close()
		f.srv.Close()
		f.g.inFlight.Wait()
		http.DefaultTransport, websocket.DefaultDialer = before, dialer
	})
	for a, store := range map[*session.Account]testLoginStore{f.host: f.hv, f.viewer: f.vv} {
		if c.g.login.policy.Enabled {
			hash := sha256.Sum256([]byte(f.srv.URL))
			code := "granted"
			if a == f.viewer {
				code = viewerCode
			}
			store[base64.RawURLEncoding.EncodeToString(hash[:])] = c.authorize(code)
		}
		a.SetLoginStore(store)
		if !strings.Contains(a.Action("connect", f.srv.URL), `"phase":"ready"`) {
			t.Fatal("fixture login")
		}
	}
	return f
}

func TestNumberedEnterprisePairing(t *testing.T) {
	c := newLoginTest(t)
	c.enable()
	f := numberedClients(t, c)
	host, err := f.host.OpenShare(f.srv.URL, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	number, old, qr := host.DeviceNumber(), host.ConnectionPassword(), host.Invite()
	if !paircode.Number(number) || len(old) != 8 || !paircode.Password(old) || qr == "" {
		t.Fatal("invalid invitation")
	}
	u, err := url.Parse(qr)
	if err != nil || len(u.Query()) != 2 || u.Query().Get("device") != host.PairingID() || u.Query().Get("claim") == "" || len(u.Fragment) != 43 {
		t.Fatal("number credentials in QR")
	}
	if err := host.ChangePassword(""); err != nil || host.ConnectionPassword() == old {
		t.Fatal("rotation", err)
	}
	if _, err := f.viewer.OpenNumber(number, old); err == nil {
		t.Fatal("previous password accepted")
	}
	if err := host.ChangePassword("0042"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.viewer.OpenNumber(number, "42"); err == nil {
		t.Fatal("lost leading zeroes")
	}
	viewer, err := f.viewer.OpenNumber(number[:3]+" "+number[3:6]+" "+number[6:], "0042")
	if err != nil {
		t.Fatal(err)
	}
	defer viewer.Close()
	next(t, host, "connected")
	next(t, viewer, "connected")
	if viewer.PairingID() != host.PairingID() || viewer.DeviceNumber() != number || host.Invite() != "" || host.ConnectionPassword() != "" || viewer.ConnectionPassword() != "" {
		t.Fatal("credential lifetime")
	}
	if host.ChangePassword("0055") == nil {
		t.Fatal("claimed room refreshed")
	}
	if _, err = f.viewer.OpenViewer(qr); err == nil {
		t.Fatal("reused QR")
	}
	if _, err = f.viewer.OpenNumber(number, "0042"); err == nil {
		t.Fatal("reused password")
	}
	done := make(chan error, 1)
	go func() { done <- f.host.BindDevice(host, "工作室") }()
	if err = f.viewer.BindDevice(viewer, "手机"); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if err = f.host.AllowReconnect(host, ""); err != nil {
		t.Fatal(err)
	}
	f.device = host.PairingID()
	viewer.Close()
	next(t, host, "offline")
	next(t, host, "ended")
	if !host.Reoffer() {
		t.Fatal("ordinary viewer exit should return a locally-enabled host to waiting")
	}
	devices, err := f.viewer.Devices()
	if err != nil || !strings.Contains(devices, number) || !strings.Contains(devices, `"canReturn":true`) {
		t.Fatal("binding did not retain number and reconnect window", err)
	}
	req, result, _ := f.request()
	again, err := f.host.OpenAuthorized(f.device, req)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	peer := <-result
	if peer.err != nil {
		t.Fatal(peer.err)
	}
	defer peer.link.Close()
	next(t, again, "connected")
	next(t, peer.link, "connected")
	if err := f.host.DisconnectDevice(f.device); err != nil {
		t.Fatal(err)
	}
	devices, err = f.viewer.Devices()
	if err != nil || !strings.Contains(devices, `"needsCode":true`) || strings.Contains(devices, `"canReturn":true`) {
		t.Fatal("disconnect did not require verification", err)
	}
	t.Log("enterprise login → auto PIN → rotate → custom PIN → encrypted connection → binding → passwordless reconnect → explicit disconnect requires verification")
}

func TestGuestRegistrationAndQR(t *testing.T) {
	c := newLoginTest(t)
	f := numberedClients(t, c)
	if _, err := f.host.OpenShare(f.srv.URL, "", ""); !errors.Is(err, session.ErrActivationRequired) {
		t.Fatal("admitted guest without activation", err)
	}
	admin := &consoleTester{t, f.srv.URL, f.srv.Client(), c.admin, nil}
	admin.do("POST", "/v1/admin/activation", "", nil, 401)
	admin.do("POST", "/v1/admin/login", "", nil, 204)
	var activation struct{ Code string }
	if json.Unmarshal(admin.do("POST", "/v1/admin/activation", "", nil, 200), &activation) != nil || len(activation.Code) != 8 {
		t.Fatal("missing activation")
	}
	host, err := f.host.OpenShare(f.srv.URL, "001234", activation.Code)
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	if _, err := f.viewer.OpenShare(f.srv.URL, "", activation.Code); !errors.Is(err, session.ErrActivationRequired) {
		t.Fatal("activation reused")
	}
	again, err := f.host.OpenShare(f.srv.URL, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if again.DeviceNumber() != host.DeviceNumber() || again.PairingID() == host.PairingID() {
		t.Fatal("wrong stable number or room")
	}
	dir := filepath.Dir(f.g.registry.root)
	restored := newGateway(c.owner)
	if err := restored.configureAdmin(c.admin, dir); err != nil {
		t.Fatal(err)
	}
	if len(restored.registry.numbers) != 1 {
		t.Fatal("number missing after restart")
	}
	for _, n := range restored.registry.numbers {
		if n.Number != host.DeviceNumber() || n.Until.IsZero() {
			t.Fatal("registration changed")
		}
	}
	data, err := os.ReadFile(restored.registry.numberPath())
	if err != nil || strings.Contains(string(data), c.owner) {
		t.Fatal("index leaked owner key")
	}
	for _, proof := range f.hv {
		if strings.Contains(string(data), proof) {
			t.Fatal("index leaked identity")
		}
	}
	pin := again.ConnectionPassword()
	viewer, err := f.viewer.OpenViewer(again.Invite())
	if err != nil {
		t.Fatal(err)
	}
	defer viewer.Close()
	next(t, again, "connected")
	next(t, viewer, "connected")
	if _, err = f.viewer.OpenNumber(again.DeviceNumber(), pin); err == nil {
		t.Fatal("claimed QR still allowed PIN")
	}
	t.Log("guest activation required once, registration persisted, QR consumed the same invitation")
}

func TestNumberedSharePolicyAndLimits(t *testing.T) {
	c := newLoginTest(t)
	c.enable()
	login := c.authorize("granted")
	body := func(id, pin string) string {
		data, _ := json.Marshal(map[string]string{"identity": id, "public": secret(), "password": pin})
		return string(data)
	}
	id := secret()
	const share = "/v1/enroll/share"
	c.call("POST", share, body(id, "1234"), c.owner, "", nil, 403)
	for _, pin := range []string{"12", "123456789", "1a23", "１２３４", " 1234"} {
		c.call("POST", share, body(id, pin), "", login, nil, 400)
	}
	get := func(id string) map[string]string {
		var data map[string]string
		w := c.call("POST", share, body(id, "1234"), "", login, nil, 200)
		if json.Unmarshal(w.Body.Bytes(), &data) != nil {
			t.Fatal("share reply")
		}
		return data
	}
	first, second := get(id), get(secret())
	if first["number"] == second["number"] {
		t.Fatal("same number on distinct computers")
	}
	join := func(n, pin string) string {
		data, _ := json.Marshal(map[string]string{"number": n, "password": pin, "public": secret()})
		return string(data)
	}
	const endpoint = "/v1/enroll/join"
	right := join(first["number"], "1234")
	c.call("POST", endpoint, right, "", "", nil, 403)
	for range 3 {
		c.call("POST", endpoint, join(first["number"], "1111"), "", login, nil, 422)
	}
	c.call("POST", endpoint, right, "", login, nil, 422)
	c.call("POST", endpoint, join(second["number"], "1234"), "", login, nil, 200)
	c.g.mu.Lock()
	p := c.g.devices[first["device"]]
	p.invitation.attempts.until = time.Now().Add(-time.Second)
	p.expiry = time.Now().Add(-time.Second)
	c.g.mu.Unlock()
	c.call("POST", endpoint, right, "", login, nil, 422)
	c.g.mu.Lock()
	c.g.accessPolicy.BoundOnly = true
	c.g.mu.Unlock()
	c.call("POST", share, body(id, "1234"), "", login, nil, 423)
	c.call("POST", endpoint, right, "", login, nil, 423)
	t.Log("enterprise required, numeric limits, per-number throttle, expiry and bound-only policy enforced")
}

func TestNumberWindowSurvivesRestartAndDoesNotSlide(t *testing.T) {
	c := newLoginTest(t)
	c.enable()
	f := numberedClients(t, c)
	start := func() *session.Link {
		t.Helper()
		h, err := f.host.OpenShare(f.srv.URL, "", "")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(h.Close)
		return h
	}
	first := start()
	if first.InviteSeconds() < 86395 || first.InviteSeconds() > 86400 {
		t.Fatal("initial window is not 24 hours")
	}
	if err := first.ChangePassword("0042"); err != nil {
		t.Fatal(err)
	}
	number, qr := first.DeviceNumber(), first.Invite()
	f.g.mu.Lock()
	deadline := f.g.devices[first.PairingID()].deadline()
	f.g.mu.Unlock()
	first.Close()
	f.host.Close()
	f.host = session.NewAccount()
	f.host.SetLoginStore(f.hv)
	if !strings.Contains(f.host.Action("connect", f.srv.URL), "\"phase\":\"ready\"") {
		t.Fatal("restore failed")
	}
	second := start()
	f.g.mu.Lock()
	sameDeadline := deadline.Equal(f.g.devices[second.PairingID()].deadline())
	f.g.mu.Unlock()
	if !sameDeadline || second.ConnectionPassword() != "0042" || number != second.DeviceNumber() || first.PairingID() == second.PairingID() {
		t.Fatal("restart changed credentials or extended their validity")
	}
	if _, err := f.viewer.OpenViewer(qr); err == nil {
		t.Fatal("previous link survived a restart")
	}
	second.Close()
	f.g.registry.mu.Lock()
	for id, record := range f.g.registry.numbers {
		record.Until = time.Now().Add(-time.Second)
		f.g.registry.numbers[id] = record
	}
	f.g.registry.mu.Unlock()
	third := start()
	if third.DeviceNumber() == number || third.ConnectionPassword() == "0042" || len(third.ConnectionPassword()) != 8 {
		t.Fatal("old pair survived expiration")
	}
	if _, err := f.viewer.OpenNumber(number, "0042"); err == nil {
		t.Fatal("old pair still accepted")
	}
}

func TestLegacyHostNumberMigration(t *testing.T) {
	root := t.TempDir()
	d := &directory{root: filepath.Join(root, "devices.json")}
	path := filepath.Join(root, "host-numbers.json")
	id := hostIndex("scope", "installation")
	legacy, _ := json.Marshal(map[string]string{id: "123456789"})
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	if err := d.loadNumbers(); err != nil {
		t.Fatal(err)
	}
	if d.numbers[id].Number != "123456789" || !d.numbers[id].Until.IsZero() {
		t.Fatal("lost the activated installation")
	}
	next, status := d.assignNumber(id)
	if status != 200 || next.Number == "123456789" || next.Until.IsZero() {
		t.Fatal("did not rotate legacy entry")
	}
	if err := d.loadNumbers(); err != nil || d.numbers[id] != next {
		t.Fatal("lost rotation on restart", err)
	}
	if old, err := os.ReadFile(path); err != nil || string(old) != string(legacy) {
		t.Fatal("legacy rollback file changed")
	}
}
