package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAuditScopedMetadataAndPersistence(t *testing.T) {
	f := pairDevices(t)
	visitor := *f.admin
	visitor.cookie = nil
	visitor.do("GET", "/v1/admin/audit", "", nil, 401)
	id, done, _ := f.request()
	host, err := f.host.AnswerDevice(f.device, id, true)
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
	room := ""
	for _, p := range f.g.devices {
		if p.binding == f.device {
			room = p.id
		}
	}
	f.g.mu.Unlock()
	visitor.do("POST", "/v1/enroll/activity", "application/json", strings.NewReader(`{"device":"`+room+`","feature":"control"}`), 401)
	visitor.do("POST", "/v1/enroll/activity", "application/json", strings.NewReader(`{"device":"`+room+`","feature":"control","payload":"forbidden"}`), 400)
	if err = viewer.link.Send("list", "spark-desktop/2", nil); err != nil {
		t.Fatal(err)
	}
	next(t, host, "list")
	for range 2 {
		for _, item := range [][2]string{
			{"action", `{"gesture":"synthetic-private-input"}`},
			{"aux", `{"type":"clipText","text":"synthetic-private-text"}`},
			{"aux", `{"type":"file","op":"offer","name":"synthetic-private-name.jpg"}`},
		} {
			if err = viewer.link.Send(item[0], item[1], nil); err != nil {
				t.Fatal(err)
			}
			next(t, host, item[0])
		}
	}
	until := time.Now().Add(3 * time.Second)
	for {
		raw := f.admin.do("GET", "/v1/admin/audit", "", nil, 200)
		if bytes.Count(raw, []byte(`"reported":true`)) == 3 {
			break
		}
		if time.Now().After(until) {
			t.Fatal("missing or duplicate feature events")
		}
		time.Sleep(15 * time.Millisecond)
	}
	f.admin.do("POST", "/v1/admin/devices/"+f.device+"/policy", "application/json", strings.NewReader(`{"revision":0,"rights":{"enabled":true}}`), 204)
	raw, err := os.ReadFile(filepath.Join(f.dir, "audit.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"synthetic-private", "工作室", "笔记本", f.owner, f.admin.key, f.admin.cookie.Value} {
		if bytes.Contains(raw, []byte(s)) {
			t.Fatal("private value written to audit log")
		}
	}
	var b auditBook
	if err = b.open(f.dir); err != nil {
		t.Fatal(err)
	}
	actions := map[string]int{}
	for i, e := range b.items {
		if e.ID != uint64(i+1) || e.At.IsZero() {
			t.Fatal("invalid order")
		}
		actions[e.Action]++
		if e.Action == "policy" && (e.Rights == nil || e.Rights.Control || e.Tag == "" || e.Binding != f.device) {
			t.Fatal("policy audit")
		}
		if e.Reported && (e.Binding != f.device || e.Room != room || e.Actor != "viewer") {
			t.Fatal("unattributed client report")
		}
	}
	for _, name := range []string{"login", "bind", "request", "accept", "clipboard", "file-offer", "control", "policy"} {
		if actions[name] != 1 {
			t.Fatalf("expected one %s event, got %d", name, actions[name])
		}
	}
}

func TestAuditRetention(t *testing.T) {
	var b auditBook
	dir := t.TempDir()
	if err := b.open(dir); err != nil {
		t.Fatal(err)
	}
	for range auditLimit + 10 {
		b.add(auditEvent{Actor: "service", Action: "closed"})
	}
	b.flush()
	var rows []auditEvent
	data, err := os.ReadFile(filepath.Join(dir, "audit.json"))
	if err != nil || json.Unmarshal(data, &rows) != nil || len(rows) != auditLimit || rows[0].ID != 11 {
		t.Fatal("retention")
	}
}
