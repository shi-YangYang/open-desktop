package desktop

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"spark-sharkode/Session"
	"spark-sharkode/Update"
	"spark-sharkode/internal/dinglogin"
)

func TestCloseInterruptsPendingRelay(t *testing.T) {
	waiting := make(chan struct{})
	release := make(chan struct{})
	relay := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(waiting)
		select {
		case <-r.Context().Done():
		case <-release:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer relay.Close()
	defer close(release)
	previous := http.DefaultTransport
	http.DefaultTransport = relay.Client().Transport
	defer func() { http.DefaultTransport = previous }()

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	p := &panel{account: session.NewDesktopAccount(ctx)}
	defer p.account.Close()
	done := make(chan accountView, 1)
	go func() { done <- p.accountState("connect", relay.URL) }()
	select {
	case <-waiting:
	case <-time.After(3 * time.Second):
		t.Fatal("relay was not contacted")
	}
	stop()
	select {
	case result := <-done:
		if result.Phase == "ready" {
			t.Fatal("a canceled request opened a session")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown waited for the relay timeout")
	}
}

func TestDingTalkLaunchAndBrowserFallback(t *testing.T) {
	var launches, revoked atomic.Int32
	relay := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/auth/policy":
			io.WriteString(w, `{"enabled":true}`)
		case "/v1/auth/dingtalk/start":
			var start dinglogin.Start
			if json.NewDecoder(r.Body).Decode(&start) != nil || start.Endpoint() == "" {
				t.Error("missing native return")
				return
			}
			id := make([]byte, 32)
			id[0] = byte(launches.Add(1))
			link := "https://" + r.Host + "/v1/auth/dingtalk/authorize?request=" + base64.RawURLEncoding.EncodeToString(id)
			json.NewEncoder(w).Encode(object{"url": link, "proof": strings.Repeat("A", 43), "ttlMs": 60000, "returnTo": start.Endpoint()})
		case "/v1/auth/logout":
			revoked.Add(1)
			w.WriteHeader(204)
		default:
			t.Error("unexpected request")
		}
	}))
	defer relay.Close()
	old := http.DefaultTransport
	http.DefaultTransport = relay.Client().Transport
	defer func() { http.DefaultTransport = old }()
	p := &panel{account: session.NewAccount()}
	defer p.account.Close()
	if p.accountState("connect", relay.URL).Phase != "login" {
		t.Fatal("expected enterprise sign-in")
	}
	var app, web string
	p.openDingTalk = func(s string) error { app = s; return nil }
	p.openBrowser = func(s string) error { web = s; return nil }
	view := p.accountState("login", "")
	link, err := url.Parse(app)
	if err != nil || link.Scheme != "dingtalk" || link.Host != "dingtalkclient" || link.Path != "/page/link" ||
		link.Query().Get("pc_slide") != "true" || !strings.HasPrefix(link.Query().Get("url"), relay.URL+"/v1/auth/dingtalk/authorize?request=") ||
		web != "" || !view.ViaDingTalk || view.URL != "" || view.DingTalkURL != "" {
		t.Fatal("expected only DingTalk to receive the encoded HTTPS launch URL")
	}
	view = p.accountState("browser", "")
	if view.Phase != "authorizing" || view.ViaDingTalk || web == "" || web == link.Query().Get("url") || revoked.Load() != 1 {
		t.Fatal("manual fallback must revoke the previous attempt and get a fresh link")
	}
	p.accountState("cancel", "")
	web = ""
	p.openDingTalk = func(string) error { return errors.New("not installed") }
	view = p.accountState("login", "")
	if view.Phase != "authorizing" || view.ViaDingTalk || web == "" || launches.Load() != 3 {
		t.Fatal("missing app should open the browser without a second login request")
	}
	p.accountState("cancel", "")
	p.openBrowser = nil
	if view = p.accountState("login", ""); view.Phase != "login" || view.Error == "" || revoked.Load() != 4 {
		t.Fatal("both launches failed: should cancel and allow another attempt")
	}
}

func TestPanelRequiresLogin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("AppData", t.TempDir())
	const local = "127.0.0.1:43125"
	p := &panel{}
	h := p.commands()
	check := func(method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://"+local+"/"+path, strings.NewReader(body))
		r.Header.Set("Origin", "http://"+local)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: got %d want %d", path, w.Code, want)
		}
		return w
	}
	for _, op := range []string{"start", "share-password", "updates/auto", "updates/check", "updates/install", "updates/cancel"} {
		check("POST", op, "{}", http.StatusUnauthorized)
	}
	for _, op := range []string{"account", "status"} {
		w := check("GET", op, "", 200)
		if !strings.Contains(w.Body.String(), `"phase":"server"`) {
			t.Fatal("initial panel was not locked")
		}
	}
	w := check("POST", "account", `{"op":"connect","value":"http://invalid"}`, 200)
	var view accountView
	if json.Unmarshal(w.Body.Bytes(), &view) != nil || view.Phase != "server" || view.Error == "" {
		t.Fatal("invalid server selection")
	}
}

type panelStore map[string]string

func (s panelStore) ReadLogin(k string) string { return s[k] }
func (s panelStore) WriteLogin(k, v string)    { s[k] = v }

func TestStartupCheckDoesNotBlockSharing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("AppData", t.TempDir())
	started, finish := make(chan struct{}), make(chan struct{})
	var requested atomic.Bool
	relay := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/auth/policy":
			io.WriteString(w, `{"enabled":false}`)
		case "/v1/enroll/share":
			requested.Store(true)
			w.WriteHeader(401) // deliberate rejection, no desktop capture
		default:
			if !strings.HasPrefix(r.URL.Path, "/v1/releases/") {
				http.NotFound(w, r)
				return
			}
			close(started)
			<-finish
			w.WriteHeader(204)
		}
	}))
	defer relay.Close()
	release := sync.OnceFunc(func() { close(finish) })
	defer release()
	old := http.DefaultTransport
	http.DefaultTransport = relay.Client().Transport
	defer func() { http.DefaultTransport = old }()
	p := &panel{account: session.NewAccount()}
	p.account.SetLoginStore(panelStore{})
	const addr = "127.0.0.1:43910"
	handler := p.commands()
	defer p.account.Close()
	if state := p.accountState("connect", relay.URL); state.Phase != "ready" {
		t.Fatalf("test account not ready: %s", state.Error)
	}
	post := func(path, body string) int {
		r := httptest.NewRequest("POST", "http://"+addr+"/"+path, strings.NewReader(body))
		r.Header.Set("Origin", "http://"+addr)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code
	}
	if post("updates/auto", `{"enabled":true}`) != 204 || readUpdateServer() != relay.URL {
		t.Fatal("setting not saved immediately")
	}
	result := make(chan int, 1)
	go func() { result <- post("updates/check", "{}") }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("missing startup check")
	}
	body, _ := json.Marshal(object{"server": relay.URL, "password": "042681"})
	if code := post("start", string(body)); code != 400 || !requested.Load() {
		t.Fatalf("background check blocked the request: %d", code)
	}
	if post("updates/auto", `{"enabled":false}`) != 204 {
		t.Fatal("cannot change setting during a check")
	}
	release()
	if <-result != 200 || readUpdateServer() != "" {
		t.Fatal("late check overwrote the user's choice")
	}
	task, err := p.account.NewDownload()
	if err != nil {
		t.Fatal(err)
	}
	defer task.Cancel()
	p.update.transfer = task
	p.update.offer = &update.Manifest{Signature: "fixture"}
	p.update.attempt = 2
	if post("updates/cancel", `{"signature":"fixture"}`) != 400 ||
		post("updates/cancel", `{"signature":"stale","attempt":2}`) != 409 ||
		post("updates/cancel", `{"signature":"fixture","attempt":1}`) != 409 ||
		post("updates/cancel", `{"signature":"fixture","attempt":2}`) != 204 || task.Cancel() {
		t.Fatal("cancellation must match the active offer and download attempt and apply only once")
	}
}
