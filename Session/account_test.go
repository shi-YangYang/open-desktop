package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"spark-sharkode/internal/devicebook"
	"spark-sharkode/internal/dinglogin"
)

func TestAccountRenewal(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/auth/heartbeat" || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("unexpected heartbeat")
		}
		switch requests.Add(1) {
		case 1:
			w.WriteHeader(503)
		case 2:
			fmt.Fprint(w, `{"ttlMs":86400000}`)
		default:
			w.WriteHeader(401)
		}
	}))
	defer server.Close()
	before := httpClient
	httpClient = server.Client()
	defer func() { httpClient = before }()
	a := NewAccount()
	a.server, a.phase, a.token = server.URL, "ready", "fixture"
	a.ctx, a.cancel = context.WithCancel(context.Background())
	ctx := a.ctx
	defer a.cancel()
	a.expires = time.Now().Add(time.Second)
	if _, err := a.permit("https://other.invalid"); err == nil {
		t.Fatal("wrong origin accepted")
	}
	a.watch(ctx, server.URL, a.token, a.expires, 10*time.Millisecond)
	if requests.Load() != 3 || ctx.Err() == nil || a.phase != "server" {
		t.Fatal("renewal, retry or revocation failed")
	}
	if _, err := a.permit(server.URL); !errors.Is(err, loginRequired) {
		t.Fatal("expired login was usable")
	}
}

func TestServerInput(t *testing.T) {
	for _, s := range []string{"https://abc@example.org", "https://example.org/?key=123", "http://example.org", "https://example.org/admin/"} {
		if _, err := loginServer(s); err == nil {
			t.Fatal("invalid relay address accepted")
		}
	}
	got, err := loginServer("spark-sharkode://desk.example.org:443?claim=fixture#media")
	if err != nil || got != "https://desk.example.org:443" {
		t.Fatal("invitation was not reduced to its origin")
	}
}

func TestBundledRelay(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/auth/policy" || r.Method != "GET" {
			t.Error("unexpected request")
		}
		calls.Add(1)
		fmt.Fprint(w, `{"enabled":true}`)
	}))
	defer server.Close()
	before, origin := httpClient, bundledRelay
	httpClient, bundledRelay = server.Client(), server.URL
	defer func() { httpClient, bundledRelay = before, origin }()
	a := NewAccount()
	check := func(op, input, phase string, wantError bool) {
		t.Helper()
		var s struct{ Phase, Server, Error string }
		if err := json.Unmarshal([]byte(a.Action(op, input)), &s); err != nil || s.Server != server.URL || s.Phase != phase || (s.Error != "") != wantError {
			t.Errorf("%s: %v", op, s)
		}
	}
	check("status", "", "server", false)
	check("connect", "https://other.invalid", "server", true)
	check("connect", "", "login", false)
	check("logout", "", "server", false)
	if calls.Load() != 1 || updateOrigin("https://old.invalid") != server.URL {
		t.Fatal("expected only the bundled origin for login and updates")
	}
}

func TestLoginDeviceScopeAndLimit(t *testing.T) {
	const origin = "https://relay.example.invalid"
	store := loginMemory{}
	a := NewAccount()
	a.SetLoginStore(store)
	id := a.loginDevice(origin)
	a.Close()
	b := NewAccount()
	defer b.Close()
	b.SetLoginStore(store)
	if !isLoginToken(id) || b.loginDevice(origin) != id || b.loginDevice("https://other.example.invalid") == id {
		t.Fatal("installation ID must survive a restart and be scoped to the relay")
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
	}))
	defer server.Close()
	before := httpClient
	httpClient = server.Client()
	defer func() { httpClient = before }()
	for _, path := range []string{"dingtalk/android", "dingtalk/finish", "dingtalk/start"} {
		_, err := authCall(context.Background(), server.URL, path, "", nil)
		want := dinglogin.DeviceLimit
		if path == "dingtalk/start" {
			want = policyChanged.Error()
		}
		if err == nil || err.Error() != want {
			t.Errorf("%s: wrong login error: %v", path, err)
		}
	}
}

func TestLoginTTL(t *testing.T) {
	sent := time.Now()
	for _, millis := range []int64{-1, 0, 86400001, 1 << 62} {
		if _, err := (loginReply{TTL: millis}).deadline(sent); err == nil {
			t.Errorf("invalid lifetime accepted: %d", millis)
		}
	}
	for _, millis := range []int64{120000, 86400000} {
		deadline, err := (loginReply{TTL: millis}).deadline(sent)
		if err != nil || deadline.Sub(sent) != time.Duration(millis)*time.Millisecond {
			t.Errorf("valid lifetime rejected: %d", millis)
		}
	}
}

type loginMemory map[string]string

func (m loginMemory) ReadLogin(k string) string { return m[k] }
func (m loginMemory) WriteLogin(k, v string)    { m[k] = v }

func TestDeviceReconciliation(t *testing.T) {
	var calls atomic.Int32
	a := NewAccount()
	defer a.Close()
	store := loginMemory{}
	a.SetLoginStore(store)
	entry := func(id string) deviceIdentity {
		return deviceIdentity{ID: id, Role: "viewer", Token: randomDeviceToken(), Secret: randomDeviceToken()}
	}
	late := entry("new")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(http.StatusNoContent)
		case 2:
			fmt.Fprint(w, "null")
		case 3:
			fmt.Fprint(w, "[] []")
		case 4:
			fmt.Fprint(w, "[]", strings.Repeat(" ", 64<<10))
		default:
			// A new binding completes while presence for the old ones is in flight.
			d, err := a.directory()
			if err != nil || a.saveDevices(d, &late) != nil {
				t.Error("concurrent bind failed")
			}
			fmt.Fprint(w, "[]")
		}
	}))
	defer srv.Close()
	defer func(before *http.Client) { httpClient = before }(httpClient)
	httpClient = srv.Client()
	a.server, a.phase, a.ctx, a.expires = srv.URL, "ready", context.Background(), time.Now().Add(time.Hour)
	raw, _ := json.Marshal([]deviceIdentity{entry("first"), entry("second")})
	store[devicesKey(srv.URL)] = string(raw)
	if err := a.EditDevice("first", "工作室", "", true); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		if _, err := a.Devices(); err == nil || store[devicesKey(srv.URL)] != string(raw) {
			t.Fatal("invalid response erased local bindings")
		}
	}
	if _, err := a.Devices(); err != nil {
		t.Fatal(err)
	}
	d, err := a.directory()
	if err != nil || len(d.devices) != 1 || d.devices[0] != late || len(a.book.notes) != 1 || a.book.notes[late.ID].LastConnected == 0 {
		t.Fatal("only the newly paired device and its note should remain")
	}
}

func TestDeviceHistoryNegotiation(t *testing.T) {
	tag, key := randomDeviceToken(), randomDeviceToken()
	legacy := `[{"role":"saved","bookKey":"` + key + `","host":"旧版"}]`
	hit := `{"rows":[],"historyTag":"` + tag + `"}`
	full := `{"rows":[],"historyTag":"` + tag + `","records":[{"bookKey":"` + key + `","host":"资料机","favorite":true}]}`
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cursor := r.Header.Get(devicebook.HistoryHeader)
		switch calls.Add(1) {
		case 1:
			fmt.Fprint(w, legacy)
		case 2, 7:
			if cursor != "1" {
				t.Error("old history survived a full array response")
			}
			fmt.Fprint(w, full)
		case 3:
			if cursor != tag {
				t.Error("client did not request unchanged history")
			}
			fmt.Fprintf(w, `{"rows":[{"role":"share","number":"123456789","host":"新共享","sharing":true}],"historyTag":%q}`, tag)
		case 4:
			fmt.Fprintf(w, `{"rows":[],"historyTag":%q}`, randomDeviceToken())
		case 5:
			fmt.Fprintf(w, `{"historyTag":%q}`, tag)
		case 6:
			fmt.Fprint(w, "[]")
		default:
			if cursor != "1" {
				t.Error("sent previous account's history tag")
			}
			fmt.Fprint(w, hit)
		}
	}))
	defer srv.Close()
	defer func(before *http.Client) { httpClient = before }(httpClient)
	httpClient = srv.Client()
	a := NewAccount()
	a.SetLoginStore(loginMemory{})
	a.server, a.phase, a.token, a.ctx, a.expires = srv.URL, "ready", "first", context.Background(), time.Now().Add(time.Hour)
	for i, want := range []string{"旧版", "资料机", "资料机", "", "", "[]", "资料机", ""} {
		if i == 7 {
			a.reset("")
			a.phase, a.token, a.ctx, a.expires = "ready", "other", context.Background(), time.Now().Add(time.Hour)
		}
		got, err := a.Devices()
		if (err != nil) != (want == "") || !strings.Contains(got, want) {
			t.Fatalf("unexpected history at step %d: %v", i+1, err)
		}
		if err == nil && (!json.Valid([]byte(got)) || strings.Contains(got, "新共享") != (i == 2)) {
			t.Fatalf("live entries did not follow the latest poll at step %d", i+1)
		}
	}
}

func TestRestoreRequiresServer(t *testing.T) {
	var status atomic.Int32
	var count atomic.Int32
	token := encoding.EncodeToString(make([]byte, 32))
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/auth/policy":
			fmt.Fprint(w, `{"enabled":true}`)
		case "/v1/auth/heartbeat":
			if r.Header.Get("Authorization") != "Bearer "+token {
				t.Error("unexpected credential")
			}
			count.Add(1)
			w.WriteHeader(int(status.Load()))
		default:
			t.Error("unexpected path")
		}
	}))
	defer srv.Close()
	old := httpClient
	httpClient = srv.Client()
	defer func() { httpClient = old }()
	origin := loginKey(srv.URL)
	saved := loginMemory{loginKey("https://elsewhere.invalid"): token}
	a := NewAccount()
	a.SetLoginStore(saved)
	a.Action("connect", srv.URL)
	if a.phase != "login" || count.Load() != 0 {
		t.Fatal("login leaked between origins")
	}
	a.Close()
	saved[origin] = token
	a = NewAccount()
	a.SetLoginStore(saved)
	defer a.Close()
	status.Store(503)
	a.Action("connect", srv.URL)
	if a.phase != "server" || saved[origin] == "" {
		t.Fatal("must lock offline but permit retry")
	}
	status.Store(401)
	a.Action("connect", srv.URL)
	if count.Load() != 2 || a.phase != "login" || saved[origin] != "" {
		t.Fatal("must clear denied login and require sign-in")
	}
}
