package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"spark-sharkode/Session/devicepolicy"
)

// A binding is a relationship, never a reusable room. Each endpoint proves
// possession of its own capability. Neither a media key nor a role token is
// written to the directory. Login leases and presence are deliberately volatile.
const (
	hostSide      = 0
	viewerSide    = 1
	onlineWindow  = 35 * time.Second
	requestWindow = 45 * time.Second
	deviceLimit   = 1024
)

type member struct {
	Name  string
	Proof [32]byte
}
type deviceRecord struct {
	Rights   *devicepolicy.Rights `json:"rights,omitempty"`
	Revision uint64               `json:"revision"`
	ID       string
	Peers    [2]member
	Scope    string
	Created  time.Time
}
type registration struct {
	peers    [2]member
	ready    chan struct{}
	complete bool
}
type deviceRequest struct {
	id           string
	token, login [32]byte
	expires      time.Time
	room         *pairing
	changed      chan struct{}
}
type deviceEntry struct {
	deviceRecord
	seen    [2]time.Time
	pending *deviceRequest
	arm     unattended
}
type unattended struct {
	login, proof [32]byte
	until        time.Time
}
type directory struct {
	// Lock order: directory -> gateway. Never wait for disk under gateway.mu.
	mu      sync.Mutex
	root    string
	entries map[string]*deviceEntry
}
type deviceView struct {
	Rights       devicepolicy.Rights `json:"rights"`
	Revision     uint64              `json:"revision"`
	ID           string              `json:"id"`
	Host         string              `json:"host"`
	Viewer       string              `json:"viewer"`
	Created      time.Time           `json:"created"`
	HostOnline   bool                `json:"hostOnline"`
	ViewerOnline bool                `json:"viewerOnline"`
	Role         string              `json:"role,omitempty"`
	Request      string              `json:"request,omitempty"`
	TrustedUntil int64               `json:"trustedUntil,omitempty"`
}
type deviceProof struct{ ID, Token, Approval string }
type deviceInput struct {
	ID, Name, Token, Request, Role string
	Hours                          int
	Proofs                         []deviceProof
}

func (g *gateway) loadDevices(dir string) error {
	d := &g.registry
	d.root = filepath.Join(dir, "devices")
	if err := g.loadAccess(dir); err != nil {
		return err
	}
	d.entries = make(map[string]*deviceEntry)
	files, err := os.ReadDir(d.root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".json") {
			continue
		}
		info, e := file.Info()
		if e != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
			return errors.New("invalid device file")
		}
		data, e := os.ReadFile(filepath.Join(d.root, file.Name()))
		var record deviceRecord
		if e != nil || json.Unmarshal(data, &record) != nil || (record.Revision != 0 && record.Rights == nil) || !deviceID(record.ID) || file.Name() != record.ID+".json" || !validName(record.Peers[0].Name) || !validName(record.Peers[1].Name) || record.Scope == "" || record.Peers[0].Proof == record.Peers[1].Proof {
			return errors.New("invalid device record")
		}
		d.entries[record.ID] = &deviceEntry{deviceRecord: record}
	}
	return nil
}
func deviceID(s string) bool { id, e := uuid.Parse(s); return e == nil && id.String() == s }
func validName(s string) bool {
	return utf8.ValidString(s) && strings.TrimSpace(s) == s && len(s) > 0 && utf8.RuneCountInString(s) <= 32 && !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) })
}
func validProof(s string) bool {
	data, e := base64.RawURLEncoding.Strict().DecodeString(s)
	return e == nil && len(data) == 32
}
func (d *directory) save(v deviceRecord) error {
	if err := os.MkdirAll(d.root, 0700); err != nil {
		return err
	}
	return saveJSON(filepath.Join(d.root, v.ID+".json"), v)
}

// Caller holds gateway.mu. New organizations and rotated relay ownership
// cannot silently inherit device relationships from a previous installation.
func (g *gateway) scope() string {
	return fmt.Sprintf("%x", digest(fmt.Sprintf("%x:%s", g.owner, g.login.policy.tag())))
}
func (e *deviceEntry) view(now time.Time) deviceView {
	return deviceView{ID: e.ID, Rights: e.rights(), Revision: e.Revision, Host: e.Peers[0].Name, Viewer: e.Peers[1].Name, Created: e.Created, HostOnline: now.Sub(e.seen[0]) < onlineWindow, ViewerOnline: now.Sub(e.seen[1]) < onlineWindow}
}
func (a *console) devices(w http.ResponseWriter, r *http.Request) {
	g := a.owner
	d := &g.registry
	d.mu.Lock()
	g.mu.Lock()
	scope := g.scope()
	g.mu.Unlock()
	now := time.Now()
	items := make([]deviceView, 0, len(d.entries))
	for _, e := range d.entries {
		if e.Scope == scope {
			items = append(items, e.view(now))
		}
	}
	d.mu.Unlock()
	sort.Slice(items, func(i, j int) bool { return items[i].Created.After(items[j].Created) })
	respond(w, items)
}

func (g *gateway) deviceRoutes(mux *http.ServeMux) {
	if g.registry.root == "" {
		return
	}
	for _, op := range []string{"bind", "presence", "request", "collect", "accept", "decline", "cancel", "unbind", "arm", "automatic"} {
		mux.HandleFunc("POST /v1/enroll/"+op, func(w http.ResponseWriter, r *http.Request) {
			var in deviceInput
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&in) != nil {
				w.WriteHeader(400)
				return
			}
			status, result := g.deviceOp(r, op, in)
			if result != nil && status == 200 {
				respond(w, result)
				return
			}
			w.WriteHeader(status)
		})
	}
}
func (g *gateway) deviceOp(r *http.Request, op string, in deviceInput) (int, any) {
	d := &g.registry
	d.mu.Lock()
	defer d.mu.Unlock()
	g.mu.Lock()
	login := digest(r.Header.Get("X-Spark-Session"))
	scope, valid := g.scope(), g.validLogin(login) && !g.draining
	g.mu.Unlock()
	if !valid {
		return 403, nil
	}
	now := time.Now()
	if op == "presence" {
		if len(in.Proofs) > 16 {
			return 400, nil
		}
		rows := make([]deviceView, 0, len(in.Proofs))
		for _, proof := range in.Proofs {
			e := d.entries[proof.ID]
			if e == nil || e.Scope != scope {
				continue
			}
			side := hostSide
			if !matches(e.Peers[0].Proof, proof.Token) {
				if !matches(e.Peers[1].Proof, proof.Token) {
					continue
				}
				side = viewerSide
			}
			e.seen[side] = now
			row := e.view(now)
			if side == hostSide && now.Before(e.arm.until) && e.arm.login == login && matches(e.arm.proof, proof.Approval) {
				row.TrustedUntil = e.arm.until.Unix()
			}
			row.Role = []string{"host", "viewer"}[side]
			if q := e.pending; side == hostSide && q != nil && q.room == nil && now.Before(q.expires) {
				row.Request = q.id
			}
			rows = append(rows, row)
		}
		return 200, rows
	}
	if !deviceID(in.ID) {
		return 400, nil
	}
	if op == "bind" {
		return g.bind(r, in, login, scope)
	}
	e := d.entries[in.ID]
	if e == nil || e.Scope != scope {
		return 410, nil
	}
	side := hostSide
	if !authorized(r, e.Peers[hostSide].Proof) {
		if !authorized(r, e.Peers[viewerSide].Proof) {
			return 410, nil
		}
		side = viewerSide
	}
	e.seen[side] = now
	actor := []string{"host", "viewer"}[side]
	event := func(action string) { g.history.add(auditEvent{Actor: actor, Action: action, Binding: e.ID}) }
	if op == "unbind" {
		if err := g.unbind(e); err != nil {
			return 500, nil
		}
		event("unbind")
		return 204, nil
	}
	rights := e.rights()
	if (op == "request" || op == "accept" || op == "automatic" || op == "collect") && (!rights.Enabled || r.Header.Get("X-Spark-Policy") != "1") {
		return 423, nil
	}
	if (op == "arm" && in.Hours != 0 || op == "automatic") && (!rights.Enabled || !rights.Unattended) {
		return 423, nil
	}
	if op == "arm" {
		if side != hostSide || in.Hours != 0 && !slices.Contains([]int{1, 8, 24}, in.Hours) {
			return 403, nil
		}
		if in.Hours == 0 {
			e.arm = unattended{}
			g.mu.Lock()
			for _, p := range g.devices {
				if p.binding == e.ID && p.automatic {
					g.remove(p)
				}
			}
			g.mu.Unlock()
			event("disarm")
			return 204, nil
		}
		if !validProof(in.Token) {
			return 400, nil
		}
		e.arm = unattended{login: login, proof: digest(in.Token), until: now.Add(time.Duration(in.Hours) * time.Hour)}
		g.history.add(auditEvent{Actor: actor, Action: "arm", Binding: e.ID, Hours: in.Hours})
		return 204, nil
	}
	if !deviceID(in.Request) {
		return 400, nil
	}
	q := e.pending
	if op == "request" {
		if side != viewerSide || !validProof(in.Token) {
			return 403, nil
		}
		if now.Sub(e.seen[hostSide]) >= onlineWindow {
			return 409, nil
		}
		if q != nil && now.Before(q.expires) {
			return 409, nil
		}
		g.mu.Lock()
		active := false
		for _, p := range g.devices {
			if p.binding == e.ID {
				active = true
				break
			}
		}
		g.mu.Unlock()
		if active || r.Context().Err() != nil {
			return 409, nil
		}
		event("request")
		e.pending = &deviceRequest{id: in.Request, token: digest(in.Token), login: login, expires: now.Add(requestWindow), changed: make(chan struct{})}
		return 204, nil
	}
	if q == nil || q.id != in.Request || !now.Before(q.expires) {
		// collect can have consumed the request just before the tab was
		// closed. Only the same viewer, request and ephemeral proof may cancel.
		if op == "cancel" && side == viewerSide {
			g.mu.Lock()
			defer g.mu.Unlock()
			for _, room := range g.devices {
				if room.binding == e.ID && room.request == in.Request && room.viewerLogin == login && matches(room.viewer, in.Token) {
					event("cancel")
					g.remove(room)
					return 204, nil
				}
			}
		}
		return 410, nil
	}
	if op == "cancel" {
		if side != viewerSide || q.login != login || !matches(q.token, in.Token) {
			return 403, nil
		}
		event("cancel")
		e.pending = nil
		if q.room == nil {
			close(q.changed)
		} else {
			g.mu.Lock()
			g.remove(q.room)
			g.mu.Unlock()
		}
		return 204, nil
	}
	if op == "collect" {
		if side != viewerSide || q.login != login || !matches(q.token, in.Token) {
			return 403, nil
		}
		if q.room == nil {
			d.mu.Unlock()
			select {
			case <-r.Context().Done():
			case <-q.changed:
			case <-time.After(7 * time.Second):
			}
			d.mu.Lock()
			if e.pending != q || !time.Now().Before(q.expires) {
				return 410, nil
			}
			if q.room == nil {
				return 204, nil
			}
		}
		g.mu.Lock()
		live := g.devices[q.room.id] == q.room && g.validPair(q.room)
		g.mu.Unlock()
		if !live {
			return 410, nil
		}
		e.pending = nil
		return 200, deviceGrant(q.room, in.Token)
	}
	if side != hostSide || q.room != nil {
		return 403, nil
	}
	if op == "decline" {
		event("decline")
		e.pending = nil
		close(q.changed)
		return 204, nil
	}
	if op == "automatic" {
		if e.arm.login != login || !now.Before(e.arm.until) || !matches(e.arm.proof, in.Token) {
			return 403, nil
		}
	} else if op != "accept" {
		return 400, nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.validLogin(q.login) || !g.validLogin(login) || scope != g.scope() || g.draining {
		return 403, nil
	}
	if len(g.devices) >= 64 {
		return 429, nil
	}
	token := secret()
	p := &pairing{audit: g.admin != nil, rights: rights, id: uuid.NewString(), session: uuid.NewString(), created: now.UTC(), expiry: now.Add(8 * time.Hour), connectBy: q.expires, host: digest(token), viewer: q.token, hostLogin: login, viewerLogin: q.login, claimed: make(chan struct{}), done: make(chan struct{}), binding: e.ID, request: q.id}
	if op == "automatic" {
		p.automatic = true
		if p.expiry.After(e.arm.until) {
			p.expiry = e.arm.until
		}
	}
	close(p.claimed)
	g.devices[p.id] = p
	p.timer = time.AfterFunc(time.Until(p.deadline()), func() { g.expire(p) })
	q.room = p
	g.roomEvent(p, actor, op)
	close(q.changed)
	return 200, deviceGrant(p, token)
}

func deviceGrant(p *pairing, token string) any {
	return map[string]any{"device": p.id, "session": p.session, "token": token, "rights": p.rights, "audit": p.audit}
}

// Both participants must independently opt in while their original one-time
// room is live. A single side timing out leaves no persistent device record.
func (g *gateway) bind(r *http.Request, in deviceInput, login [32]byte, scope string) (int, any) {
	if !validName(in.Name) || !validProof(in.Token) || !slices.Contains([]string{"host", "viewer"}, in.Role) {
		return 400, nil
	}
	d := &g.registry
	if len(d.entries) >= deviceLimit {
		return 429, nil
	}
	g.mu.Lock()
	p := g.devices[in.ID]
	if p == nil || p.binding != "" || p.room == nil || p.room.peers[0] == nil || p.room.peers[1] == nil || !g.validPair(p) || g.scope() != scope {
		g.mu.Unlock()
		return 410, nil
	}
	side := hostSide
	if in.Role == "viewer" {
		side = viewerSide
	}
	expected, user := p.host, p.hostLogin
	if side == viewerSide {
		expected, user = p.viewer, p.viewerLogin
	}
	if !authorized(r, expected) || login != user {
		g.mu.Unlock()
		return 403, nil
	}
	if p.registration == nil {
		p.registration = &registration{ready: make(chan struct{})}
	}
	reg := p.registration
	g.mu.Unlock()
	if reg.complete || reg.peers[side].Name != "" {
		return 409, nil
	}
	reg.peers[side] = member{Name: in.Name, Proof: digest(in.Token)}
	if reg.peers[1-side].Name == "" {
		d.mu.Unlock()
		select {
		case <-r.Context().Done():
		case <-p.done:
		case <-time.After(9 * time.Second):
		case <-reg.ready:
		}
		d.mu.Lock()
		if !reg.complete {
			reg.peers[side] = member{}
			return 409, nil
		}
	} else {
		v := deviceRecord{ID: p.id, Peers: reg.peers, Created: time.Now().UTC(), Scope: scope}
		if v.Peers[0].Proof == v.Peers[1].Proof || d.save(v) != nil {
			reg.peers[side] = member{}
			return 500, nil
		}
		now := time.Now()
		d.entries[v.ID] = &deviceEntry{deviceRecord: v, seen: [2]time.Time{now, now}}
		g.history.add(auditEvent{Actor: "peers", Action: "bind", Binding: v.ID, Room: p.id})
		reg.complete = true
		close(reg.ready)
	}
	return 200, map[string]string{"id": p.id}
}
func (g *gateway) unbind(e *deviceEntry) error {
	d := &g.registry
	if err := os.Remove(filepath.Join(d.root, e.ID+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	delete(d.entries, e.ID)
	g.resetDevice(e)
	return nil
}

// Reset in-memory authorization, pending callbacks, the original invitation and
// all grant transports. A reconnect must negotiate the new policy from scratch.
func (g *gateway) resetDevice(e *deviceEntry) {
	e.arm = unattended{}
	if q := e.pending; q != nil && q.room == nil {
		close(q.changed)
	}
	e.pending = nil
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, p := range g.devices {
		if p.binding == e.ID || p.id == e.ID {
			g.remove(p)
		}
	}
}
