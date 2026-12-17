package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"spark-sharkode/Session"
)

type testLoginStore map[string]string

func (s testLoginStore) ReadLogin(key string) string { return s[key] }
func (s testLoginStore) WriteLogin(key, value string) {
	if value == "" {
		delete(s, key)
	} else {
		s[key] = value
	}
}

func TestClientLoginPairing(t *testing.T) {
	c := newLoginTest(t)
	srv := httptest.NewTLSServer(c.h)
	defer srv.Close()
	c.g.login.provider.origin = srv.URL
	// Only the loopback test authority is trusted for this test.
	before, dialer := http.DefaultTransport, websocket.DefaultDialer
	http.DefaultTransport = srv.Client().Transport
	ws := *dialer
	ws.TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	websocket.DefaultDialer = &ws
	defer func() { http.DefaultTransport, websocket.DefaultDialer = before, dialer }()
	check := func(a *session.Account, op, value, phase string) string {
		t.Helper()
		raw := a.Action(op, value)
		var s struct{ Phase, Server, URL, Error string }
		if json.Unmarshal([]byte(raw), &s) != nil || s.Phase != phase || s.Error != "" || strings.Contains(raw, "proof") || strings.Contains(raw, "token") {
			t.Fatalf("%s: expected %s, got %s: %s", op, phase, s.Phase, s.Error)
		}
		return s.URL
	}
	signIn := func(a *session.Account) {
		t.Helper()
		check(a, "connect", srv.URL, "login")
		if _, err := a.OpenHost(srv.URL, c.owner); err == nil {
			t.Fatal("unauthenticated start")
		}
		browser, err := url.Parse(check(a, "login", "", "confirm"))
		if err != nil {
			t.Fatal("browser URL")
		}
		redirect := c.call("GET", browser.RequestURI(), "", "", "", nil, 302)
		dst, _ := url.Parse(redirect.Header().Get("Location"))
		page := c.call("GET", callbackPath+"?state="+dst.Query().Get("state")+"&authCode=granted", "", "", "", redirect.Result().Cookies()[0], 200)
		code := regexp.MustCompile(`<b>([0-9]{8})</b>`).FindStringSubmatch(page.Body.String())
		if code == nil {
			t.Fatal("browser confirmation missing")
		}
		check(a, "confirm", code[1], "ready")
	}
	host, viewer := session.NewAccount(), session.NewAccount()
	check(host, "connect", srv.URL, "ready")
	check(host, "logout", "", "server")
	c.enable()
	signIn(host)
	defer host.Action("logout", "")
	link, err := host.OpenHost(srv.URL, c.owner)
	if err != nil {
		t.Fatal(err)
	}
	defer link.Close()
	if _, err := viewer.OpenViewer(link.Invite(), true); err == nil {
		t.Fatal("viewer skipped login")
	}
	store := testLoginStore{}
	viewer.SetLoginStore(store)
	signIn(viewer)
	if len(store) != 1 {
		t.Fatal("confirmed login not saved")
	}
	viewer.Close()
	viewer = session.NewAccount()
	viewer.SetLoginStore(store)
	check(viewer, "connect", srv.URL, "ready")
	if len(c.g.login.leases) != 2 {
		t.Fatal("resume must renew the same login")
	}
	t.Log("reopened client renewed its saved login before pairing")
	view, err := viewer.OpenViewer(link.Invite(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer view.Close()
	next(t, link, "connected")
	next(t, view, "connected")
	c.g.mu.Lock()
	var done chan struct{}
	for _, pair := range c.g.devices {
		done = pair.done
	}
	c.g.mu.Unlock()
	check(viewer, "logout", "", "server")
	if len(store) != 0 {
		t.Fatal("logout kept login on device")
	}
	check(viewer, "connect", srv.URL, "login")
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("viewer logout left a live room")
	}
	t.Log("disabled → sign-in required → two confirmed clients connected → logout revoked both roles")
}
