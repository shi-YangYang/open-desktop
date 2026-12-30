package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"spark-sharkode/Session"
)

type deviceFixture struct {
	t            *testing.T
	g            *gateway
	dir, owner   string
	srv          *httptest.Server
	admin        *consoleTester
	host, viewer *session.Account
	hv, vv       testLoginStore
	device       string
}

func pairDevices(t *testing.T) *deviceFixture {
	t.Helper()
	return pairWithReconnect(t, false)
}

func pairWithReconnect(t *testing.T, reconnect bool) *deviceFixture {
	t.Helper()
	f := &deviceFixture{t: t, dir: t.TempDir(), owner: secret(), host: session.NewAccount(), viewer: session.NewAccount(), hv: testLoginStore{}, vv: testLoginStore{}}
	f.g = newGateway(f.owner)
	admin := secret()
	if e := f.g.configureAdmin(admin, f.dir); e != nil {
		t.Fatal(e)
	}
	f.srv = httptest.NewTLSServer(f.g.handler())
	f.admin = &consoleTester{t, f.srv.URL, f.srv.Client(), admin, nil}
	f.admin.do("POST", "/v1/admin/login", "", nil, 204)
	transport, dialer := http.DefaultTransport, websocket.DefaultDialer
	http.DefaultTransport = f.srv.Client().Transport
	ws := *dialer
	ws.TLSClientConfig = f.srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	websocket.DefaultDialer = &ws
	t.Cleanup(func() {
		f.host.Close()
		f.viewer.Close()
		f.g.mu.Lock()
		for _, p := range f.g.devices {
			f.g.remove(p)
		}
		f.g.mu.Unlock()
		f.srv.Close()
		// Upgraded connections can still be flushing the room close event.
		f.g.inFlight.Wait()
		http.DefaultTransport, websocket.DefaultDialer = transport, dialer
	})
	f.host.SetLoginStore(f.hv)
	f.viewer.SetLoginStore(f.vv)
	for _, a := range []*session.Account{f.host, f.viewer} {
		if !strings.Contains(a.Action("connect", f.srv.URL), `"phase":"ready"`) {
			t.Fatal("connect")
		}
	}
	host, e := f.host.OpenHost(f.srv.URL, f.owner)
	if e != nil {
		t.Fatal(e)
	}
	defer host.Close()
	viewer, e := f.viewer.OpenViewer(host.Invite())
	if e != nil {
		t.Fatal(e)
	}
	defer viewer.Close()
	next(t, host, "connected")
	next(t, viewer, "connected")
	done := make(chan error, 1)
	go func() { done <- f.host.BindDevice(host, "工作室") }()
	if e = f.viewer.BindDevice(viewer, "笔记本"); e != nil {
		t.Fatal(e)
	}
	if e = <-done; e != nil {
		t.Fatal(e)
	}
	if reconnect {
		if f.viewer.AllowReconnect(viewer, "") == nil {
			t.Fatal("viewer granted itself access")
		}
		if e = f.host.AllowReconnect(host, "virtual-office"); e != nil {
			t.Fatal(e)
		}
		viewer.Close()
		next(t, host, "offline")
		next(t, host, "ended")
	}
	raw, e := f.host.Devices()
	var rows []deviceView
	if e != nil || json.Unmarshal([]byte(raw), &rows) != nil || len(rows) != 1 || rows[0].Role != "host" || !rows[0].ViewerOnline || rows[0].Viewer != "笔记本" {
		t.Fatal("invalid directory", e)
	}
	f.device = rows[0].ID
	return f
}

type answerResult struct {
	link *session.Link
	err  error
}

func (f *deviceFixture) request() (string, chan answerResult, *session.DeviceCall) {
	f.t.Helper()
	return f.requestWithCode("")
}

func (f *deviceFixture) requestWithCode(code string) (string, chan answerResult, *session.DeviceCall) {
	f.t.Helper()
	call, e := f.viewer.RequestDeviceWithCode(f.device, code)
	if e != nil {
		f.t.Fatal(e)
	}
	ch := make(chan answerResult, 1)
	go func() { l, e := call.AwaitConnection(); ch <- answerResult{l, e} }()
	abandon := func() {
		call.Cancel()
		// AwaitConnection withdraws the request over HTTP before it exits.
		// Finish that work before the fixture restores its test transport.
		if result := <-ch; result.link != nil {
			result.link.Close()
		}
	}
	limit := time.Now().Add(3 * time.Second)
	for time.Now().Before(limit) {
		raw, err := f.host.Devices()
		var rows []deviceView
		if err == nil {
			err = json.Unmarshal([]byte(raw), &rows)
		}
		// A same-account destination also has a display-only local history
		// row. The actual request must be on the one proven host binding.
		rows = slices.DeleteFunc(rows, func(row deviceView) bool {
			return row.Role == "self" && validProof(row.BookKey) && row.Request == "" && !row.Rights.Enabled
		})
		if err != nil || len(rows) != 1 || rows[0].Role != "host" || rows[0].ID != f.device {
			abandon()
			f.t.Fatal("host presence", err)
		}
		if rows[0].Request != "" {
			return rows[0].Request, ch, call
		}
		time.Sleep(10 * time.Millisecond)
	}
	abandon()
	f.t.Fatal("missing request")
	return "", nil, nil
}
func TestExplicitTimeLimitedApproval(t *testing.T) {
	f := pairDevices(t)
	id := f.device
	req, done, _ := f.request()
	if _, err := f.host.OpenAuthorized(id, req); err == nil {
		t.Fatal("binding itself granted unattended control")
	}
	if err := f.viewer.AuthorizeDevice(id, 1); err == nil {
		t.Fatal("remote side armed host")
	}
	if err := f.host.AuthorizeDevice(id, 48); err == nil {
		t.Fatal("unbounded grant")
	}
	if err := f.host.AuthorizeDevice(id, 1); err != nil {
		t.Fatal(err)
	}
	before, err := f.host.Devices()
	if err != nil || !strings.Contains(before, "trustedUntil") {
		t.Fatal("authorization not visible", err)
	}
	f.host.ClearApprovals()
	if _, err := f.host.OpenAuthorized(id, req); err == nil {
		t.Fatal("local stop did not disarm")
	}
	if err = f.host.AuthorizeDevice(id, 1); err != nil {
		t.Fatal(err)
	}
	host, err := f.host.OpenAuthorized(id, req)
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
	f.g.mu.Lock()
	var present bool
	for _, p := range f.g.devices {
		if p.automatic && p.binding == id && time.Until(p.expiry) <= time.Hour {
			present = true
		}
	}
	f.g.mu.Unlock()
	if !present {
		t.Fatal("missing relay deadline")
	}
	if err = f.host.AuthorizeDevice(id, 0); err != nil {
		t.Fatal(err)
	}
	if raw, e := f.host.Devices(); e != nil || strings.Contains(raw, "trustedUntil") {
		t.Fatal("authorization retained")
	}
	f.g.mu.Lock()
	defer f.g.mu.Unlock()
	for _, p := range f.g.devices {
		if p.automatic {
			t.Fatal("automatic grant survived revoke")
		}
	}
}

func TestRememberedDeviceApproval(t *testing.T) {
	f := pairDevices(t)
	disk, e := os.ReadFile(filepath.Join(f.dir, "devices", f.device+".json"))
	if e != nil {
		t.Fatal(e)
	}
	admin := string(f.admin.do("GET", "/v1/admin/devices", "", nil, 200))
	if !strings.Contains(admin, "工作室") || strings.Contains(admin, "Proof") || strings.Contains(admin, "Scope") {
		t.Fatal("admin device summary")
	}
	for _, vault := range []testLoginStore{f.hv, f.vv} {
		var notes, binding string
		for key, raw := range vault {
			if strings.HasPrefix(key, "devices-notes-") {
				notes = raw
			} else {
				binding = raw
			}
		}
		if !strings.Contains(notes, f.device) || len(vault) != 2 {
			t.Fatal("expected separate binding and local directory records")
		}
		var saved []struct{ Token, Secret string }
		if json.Unmarshal([]byte(binding), &saved) != nil || len(saved) != 1 {
			t.Fatal("expected secure vault entry")
		}
		for _, s := range []string{saved[0].Token, saved[0].Secret} {
			if len(s) != 43 || strings.Contains(string(disk), s) || strings.Contains(admin, s) || strings.Contains(notes, s) {
				t.Fatal("stored plaintext proof or device key")
			}
		}
	}
	g2 := newGateway(f.owner)
	if e = g2.configureAdmin(secret(), f.dir); e != nil {
		t.Fatal(e)
	}
	entry := g2.registry.entries[f.device]
	if entry == nil || entry.view(time.Now()).HostOnline {
		t.Fatal("presence persisted across restart")
	}
	if _, e = f.host.RequestDevice(f.device); e == nil {
		t.Fatal("role escalation")
	}
	req, done, _ := f.request()
	if _, e = f.viewer.AnswerDevice(f.device, req, true); e == nil {
		t.Fatal("viewer accepted its own request")
	}
	if _, e = f.host.AnswerDevice(f.device, req, false); e != nil {
		t.Fatal(e)
	}
	if result := <-done; result.err == nil || result.link != nil {
		t.Fatal("decline ignored")
	}
	req, done, cancel := f.request()
	cancel.Cancel()
	if result := <-done; result.err == nil {
		t.Fatal("cancel ignored")
	}
	if _, e = f.host.AnswerDevice(f.device, req, true); e == nil {
		t.Fatal("late approval")
	}
	req, done, _ = f.request()
	host, e := f.host.AnswerDevice(f.device, req, true)
	if e != nil {
		t.Fatal(e)
	}
	defer host.Close()
	viewer := <-done
	if viewer.err != nil {
		t.Fatal(viewer.err)
	}
	defer viewer.link.Close()
	next(t, host, "connected")
	next(t, viewer.link, "connected")
	if host.Invite() != "" || host.InviteSeconds() != 0 {
		t.Fatal("reusable invite")
	}
	if e = viewer.link.Send("list", "", nil); e != nil {
		t.Fatal(e)
	}
	next(t, host, "list")
	if e = host.Send("aux", "{}", nil); e == nil {
		t.Fatal("legacy peer received aux")
	}
	if e = viewer.link.Send("list", session.DesktopExtensions, nil); e != nil {
		t.Fatal(e)
	}
	next(t, host, "list")
	for _, direction := range [][2]*session.Link{{host, viewer.link}, {viewer.link, host}} {
		const packet = `{"type":"clipText","text":"synthetic"}`
		if e = direction[0].Send("aux", packet, nil); e != nil {
			t.Fatal(e)
		}
		if got := next(t, direction[1], "aux"); got.Body != packet {
			t.Fatal("aux delivery")
		}
	}
	if _, e = f.host.AnswerDevice(f.device, req, true); e == nil {
		t.Fatal("approval replay")
	}
	if e = f.host.ForgetDevice(f.device); e != nil {
		t.Fatal(e)
	}
	if rows, e := f.viewer.Devices(); e != nil || rows != "[]" || len(f.vv) != 0 || len(f.hv) != 0 {
		t.Fatal("revoke not propagated", e)
	}
	f.g.mu.Lock()
	defer f.g.mu.Unlock()
	for _, p := range f.g.devices {
		if p.binding == f.device {
			t.Fatal("room survived revoke")
		}
	}
}

func TestLocalDeviceBook(t *testing.T) {
	f := pairDevices(t)
	var rows []struct {
		Alias, Host, Group string
		Favorite           bool
		LastConnected      int64
	}
	if err := f.viewer.EditDevice("share:123456789", "临时", "", true); err == nil {
		t.Fatal("temporary discovery accepted")
	}
	if err := f.viewer.EditDevice(f.device, "家中\n电脑", "", false); err == nil {
		t.Fatal("multiline alias accepted")
	}
	if err := f.viewer.EditDevice(f.device, "  家中电脑 ", "  私人 ", true); err != nil {
		t.Fatal(err)
	}
	other, err := f.host.Devices()
	admin := string(f.admin.do("GET", "/v1/admin/devices", "", nil, 200))
	if err != nil || strings.Contains(other+admin, "家中电脑") || strings.Contains(other+admin, "私人") {
		t.Fatal("local preferences leaked", err)
	}
	reopened := session.NewAccount()
	defer reopened.Close()
	reopened.SetLoginStore(f.vv)
	reopened.Action("connect", f.srv.URL)
	raw, err := reopened.Devices()
	if err != nil || json.Unmarshal([]byte(raw), &rows) != nil || len(rows) != 1 {
		t.Fatal("reopen directory", err)
	}
	row := rows[0]
	if row.Alias != "家中电脑" || row.Group != "私人" || !row.Favorite || row.LastConnected == 0 || row.Host != "工作室" {
		t.Fatal("missing preferences or overwritten device name", row)
	}
	if err = reopened.ForgetDevice(f.device); err != nil || len(f.vv) != 0 {
		t.Fatal("unbinding left local device metadata behind", err)
	}
	if err = reopened.EditDevice(f.device, "已解绑", "", true); err == nil {
		t.Fatal("edited a removed binding")
	}
}
func TestClosedApprovalDoesNotBlockNewRequest(t *testing.T) {
	f := pairDevices(t)
	// The host accepted, but the room was stopped before the viewer collected it.
	now := time.Now()
	p := &pairing{id: "ended", binding: f.device, done: make(chan struct{}), timer: time.NewTimer(time.Hour)}
	f.g.registry.mu.Lock()
	f.g.mu.Lock()
	f.g.devices[p.id] = p
	f.g.registry.entries[f.device].pending = &deviceRequest{room: p, expires: now.Add(requestWindow)}
	f.g.mu.Unlock()
	f.g.registry.mu.Unlock()
	if !f.g.endSession(p.id) {
		t.Fatal("unable to end first session")
	}
	req, done, call := f.request()
	defer call.Cancel()
	if _, err := f.host.AnswerDevice(f.device, req, false); err != nil {
		t.Fatal(err)
	}
	if result := <-done; result.err == nil {
		t.Fatal("declined request should not connect")
	}
}
