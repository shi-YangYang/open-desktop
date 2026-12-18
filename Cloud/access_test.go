package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestAccessPolicyAndLiveRevocation(t *testing.T) {
	f := pairDevices(t)
	url := "/v1/admin/devices/" + f.device
	post := func(path, body string, code int) {
		f.admin.do("POST", path, "application/json", strings.NewReader(body), code)
	}
	admin := *f.admin
	admin.cookie = nil
	admin.do("POST", url+"/policy", "application/json", strings.NewReader("{}"), 401)
	post(url+"/policy", `{"revision":0}`, 400)
	post("/v1/admin/device-policy", `{"boundOnly":true,"revision":0}`, 204)
	post("/v1/admin/device-policy", `{"boundOnly":false,"revision":0}`, 409)
	if l, err := f.host.OpenHost(f.srv.URL, f.owner); err == nil {
		l.Close()
		t.Fatal("one-time invite allowed")
	}
	req, done, _ := f.request()
	post(url+"/policy", `{"revision":0,"rights":{"enabled":true,"control":false}}`, 204)
	if got := <-done; got.err == nil {
		t.Fatal("old pending request survived policy change")
	}
	if _, err := f.host.AnswerDevice(f.device, req, true); err == nil {
		t.Fatal("old request accepted")
	}
	if err := f.host.AuthorizeDevice(f.device, 1); err == nil {
		t.Fatal("unauthorized arm")
	}
	post(url+"/policy", `{"revision":0,"rights":{"enabled":true,"files":true}}`, 409)
	g := newGateway(f.owner)
	if err := g.configureAdmin(secret(), f.dir); err != nil {
		t.Fatal(err)
	}
	e := g.registry.entries[f.device]
	if !g.accessPolicy.BoundOnly || g.accessPolicy.Revision != 1 || e == nil || e.Revision != 1 || !e.rights().Enabled || e.rights().Control {
		t.Fatal("restart lost policies")
	}
	req, done, _ = f.request()
	h, err := f.host.AnswerDevice(f.device, req, true)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	v := <-done
	if v.err != nil {
		t.Fatal(v.err)
	}
	defer v.link.Close()
	next(t, h, "connected")
	next(t, v.link, "connected")
	if h.Allows("control") || v.link.Allows("control") || v.link.Send("action", "{}", nil) == nil {
		t.Fatal("read only grant allowed input")
	}
	if err = v.link.Send("list", "spark-desktop/2", nil); err != nil {
		t.Fatal(err)
	}
	next(t, h, "list")
	if err = h.Send("aux", `{"type":"audio"}`, nil); err == nil {
		t.Fatal("sent audio")
	}
	if err = v.link.Send("aux", `{"type":"file"}`, nil); err == nil {
		t.Fatal("sent file")
	}
	if err = v.link.Send("aux", `{"type":"clipState","enabled":true}`, nil); err == nil {
		t.Fatal("sent clipboard")
	}
	if err = v.link.Send("aux", `{"type":"tune"}`, nil); err != nil {
		t.Fatal(err)
	}
	next(t, h, "aux")
	post(url+"/policy", `{"revision":1,"rights":{"enabled":false}}`, 204)
	f.g.mu.Lock()
	for _, p := range f.g.devices {
		if p.binding == f.device {
			t.Error("connection not revoked")
		}
	}
	f.g.mu.Unlock()
	rows, err := f.viewer.Devices()
	var views []deviceView
	if err != nil || json.Unmarshal([]byte(rows), &views) != nil || len(views) != 1 || views[0].Rights.Enabled {
		t.Fatal("disabled row should remain visible")
	}
	c, err := f.viewer.RequestDevice(f.device, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.AwaitConnection(); err == nil {
		t.Fatal("disabled device issued grant")
	}
	post(url+"/revoke", `{"revision":1}`, 409)
	post(url+"/revoke", `{"revision":2}`, 204)
	if rows, err = f.host.Devices(); err != nil || rows != "[]" {
		t.Fatal("revoked row", err)
	}
	post("/v1/admin/device-policy", `{"revision":1,"boundOnly":false}`, 204)
	one, err := f.host.OpenHost(f.srv.URL, f.owner)
	if err != nil {
		t.Fatal(err)
	}
	defer one.Close()
	post("/v1/admin/device-policy", `{"revision":2,"boundOnly":true}`, 204)
	f.g.mu.Lock()
	defer f.g.mu.Unlock()
	for _, p := range f.g.devices {
		if p.binding == "" && time.Now().Before(p.deadline()) {
			t.Fatal("old invitation still claimable")
		}
	}
}
