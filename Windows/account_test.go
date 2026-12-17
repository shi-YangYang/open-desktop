package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
	for _, op := range []string{"start", "updates/check", "updates/install"} {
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
