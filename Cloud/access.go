package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"spark-sharkode/Session/devicepolicy"
)

// This global gate is also checked under gateway.mu in begin, not just by
// the UI. Existing one-time grants are removed before the update returns.
type accessPolicy struct {
	BoundOnly bool   `json:"boundOnly"`
	Revision  uint64 `json:"revision"`
}

func (e *deviceEntry) rights() devicepolicy.Rights {
	if e.Rights == nil {
		return devicepolicy.Default()
	} // pre-policy record
	return *e.Rights
}

func (g *gateway) loadAccess(dir string) error {
	file := filepath.Join(dir, "access-policy.json")
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var p struct {
		BoundOnly *bool  `json:"boundOnly"`
		Revision  uint64 `json:"revision"`
	}
	if len(b) > 1024 || !readOne(bytes.NewReader(b), &p) || p.BoundOnly == nil || p.Revision == 0 {
		return errors.New("invalid access policy")
	}
	g.accessPolicy = accessPolicy{BoundOnly: *p.BoundOnly, Revision: p.Revision}
	return nil
}
func readOne(r io.Reader, v any) bool {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	return dec.Decode(v) == nil && dec.Decode(new(any)) == io.EOF
}

func (a *console) access(w http.ResponseWriter, r *http.Request) {
	g := a.owner
	d := &g.registry
	if r.Method == "GET" {
		g.mu.Lock()
		p := g.accessPolicy
		g.mu.Unlock()
		respond(w, p)
		return
	}
	var input struct {
		BoundOnly *bool
		Revision  *uint64
	}
	if !readOne(http.MaxBytesReader(w, r.Body, 1024), &input) || input.BoundOnly == nil || input.Revision == nil {
		fail(w, 400, "请提供完整接入策略")
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	p := g.accessPolicy // all writers hold directory.mu and gateway.mu
	if p.Revision != *input.Revision {
		fail(w, 409, "接入策略已更新，请刷新后重试")
		return
	}
	if p.BoundOnly == *input.BoundOnly {
		w.WriteHeader(204)
		return
	}
	p.BoundOnly = *input.BoundOnly
	p.Revision++
	if err := saveJSON(filepath.Join(filepath.Dir(d.root), "access-policy.json"), p); err != nil {
		fail(w, 500, "接入策略保存失败")
		return
	}
	g.mu.Lock()
	g.accessPolicy = p
	if p.BoundOnly {
		for _, room := range g.devices {
			if room.binding == "" {
				g.remove(room)
			}
		}
	}
	g.mu.Unlock()
	action := "invites-enabled"
	if p.BoundOnly {
		action = "bound-only"
	}
	a.record(r, auditEvent{Action: action})
	w.WriteHeader(204)
}

func (a *console) editDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	revoke := strings.HasSuffix(r.URL.Path, "/revoke")
	var input struct {
		Revision *uint64
		Rights   *devicepolicy.Rights
	}
	if !deviceID(id) || !readOne(http.MaxBytesReader(w, r.Body, 2048), &input) || input.Revision == nil || revoke != (input.Rights == nil) {
		fail(w, 400, "请提供正确的绑定和权限")
		return
	}
	g := a.owner
	d := &g.registry
	d.mu.Lock()
	defer d.mu.Unlock()
	g.login.write.Lock()
	defer g.login.write.Unlock()
	e := d.entries[id]
	g.mu.Lock()
	scope := g.scope()
	g.mu.Unlock()
	if e == nil || e.Scope != scope {
		fail(w, 404, "此绑定已不存在")
		return
	}
	if *input.Revision != e.Revision {
		fail(w, 409, "设备权限已更新，请刷新后重试")
		return
	}
	if revoke {
		if err := g.unbind(e); err != nil {
			fail(w, 500, "解除绑定失败")
			return
		}
		a.record(r, auditEvent{Action: "revoke", Binding: id})
	} else if *input.Rights != e.rights() {
		record := e.deviceRecord
		record.Rights = input.Rights
		record.Revision++
		if err := d.save(record); err != nil {
			fail(w, 500, "保存权限失败")
			return
		}
		e.deviceRecord = record
		g.resetDevice(e)
		a.record(r, auditEvent{Action: "policy", Binding: id, Rights: input.Rights})
	}
	w.WriteHeader(204)
}
