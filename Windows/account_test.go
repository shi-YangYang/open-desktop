package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"spark-sharkode/Update"
)

func TestPanelRequiresLogin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("AppData", t.TempDir())
	const local = "127.0.0.1:43125"
	p := &panel{}
	h := p.handler(local, "/test/")
	check := func(method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://"+local+"/test/"+path, strings.NewReader(body))
		r.Header.Set("Origin", "http://"+local)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: got %d want %d", path, w.Code, want)
		}
		return w
	}
	for _, op := range []string{"start", "updates/auto", "updates/check", "updates/install", "updates/cancel"} {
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
func TestStartupCheckDoesNotBlockSharing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("AppData", t.TempDir())
	started, finish := make(chan struct{}), make(chan struct{})
	relay := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/auth/policy":
			io.WriteString(w, `{"enabled":false}`)
		case "/v1/enroll/start":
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
	p := &panel{}
	const addr = "127.0.0.1:43910"
	handler := p.handler(addr, "/client/")
	defer p.account.Close()
	if state := p.accountState("connect", relay.URL); state.Phase != "ready" {
		t.Fatalf("test account not ready: %s", state.Error)
	}
	post := func(path, body string) int {
		r := httptest.NewRequest("POST", "http://"+addr+"/client/"+path, strings.NewReader(body))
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
	body, _ := json.Marshal(object{"server": relay.URL, "key": strings.Repeat("x", 32)})
	if code := post("start", string(body)); code != 400 {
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
	if post("updates/cancel", `{"signature":"stale"}`) != 409 || post("updates/cancel", `{"signature":"fixture"}`) != 204 || task.Cancel() {
		t.Fatal("cancellation must match the active offer and apply only once")
	}
}
