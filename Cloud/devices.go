package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"spark-sharkode/Session/devicepolicy"
	"spark-sharkode/internal/devicebook"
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
	// Scoped display identity only. Never use it to authorize a connection.
	Install string `json:"install,omitempty"`
}
type deviceRecord struct {
	HostIndex string               `json:"hostIndex,omitempty"`
	Rights    *devicepolicy.Rights `json:"rights,omitempty"`
	Revision  uint64               `json:"revision"`
	ID        string
	Peers     [2]member
	Scope     string
	Created   time.Time
}
type registration struct {
	peers    [2]member
	ready    chan struct{}
	complete bool
}
type deviceRequest struct {
	share        string // live invitation that authorized this request, never a stored grant
	id           string
	token, login [32]byte
	verifiedBy   [32]byte
	expires      time.Time
	room         *pairing
	changed      chan struct{}
}
type deviceEntry struct {
	deviceRecord
	viewerDevice [32]byte // installation from the authenticated viewer, in memory only
	hostSince    time.Time
	seen         [2]time.Time
	pending      *deviceRequest
	arm          unattended
	codeRequired bool
	code         deviceCode
}
type unattended struct {
	renewable    bool
	present      bool
	locked       bool // volatile; only visible to the still-authorized viewer
	login, proof [32]byte
	until        time.Time
}
type directory struct {
	// Lock order: directory -> gateway. Never wait for disk under gateway.mu.
	mu      sync.Mutex
	root    string
	entries map[string]*deviceEntry
	numbers hostNumbers
	books   map[string]bookSnapshot
}
type deviceView struct {
	devicebook.Note
	BookKey       string `json:"bookKey,omitempty"`
	target        bookTarget
	AccountJoin   bool                `json:"accountJoin,omitempty"`
	NeedsPassword bool                `json:"needsPassword,omitempty"`
	OnlineSince   int64               `json:"onlineSince,omitempty"`
	Sharing       bool                `json:"sharing,omitempty"`
	Number        string              `json:"number,omitempty"`
	Connected     bool                `json:"connected,omitempty"`
	Rights        devicepolicy.Rights `json:"rights"`
	Revision      uint64              `json:"revision"`
	ID            string              `json:"id"`
	Host          string              `json:"host"`
	Viewer        string              `json:"viewer"`
	Created       time.Time           `json:"created"`
	HostLocked    bool                `json:"hostLocked,omitempty"`
	HostOnline    bool                `json:"hostOnline"`
	ViewerOnline  bool                `json:"viewerOnline"`
	Role          string              `json:"role,omitempty"`
	Request       string              `json:"request,omitempty"`
	NeedsCode     bool                `json:"needsCode,omitempty"`
	CanReturn     bool                `json:"canReturn,omitempty"`
	Verified      bool                `json:"verified,omitempty"`
	TrustedUntil  int64               `json:"trustedUntil,omitempty"`
}

func (g *gateway) loadDevices(dir string) error {
	d := &g.registry
	d.root = filepath.Join(dir, "devices")
	if err := g.loadAccess(dir); err != nil {
		return err
	}
	if err := d.loadNumbers(); err != nil {
		return err
	}
	d.entries = make(map[string]*deviceEntry)
	d.books = make(map[string]bookSnapshot)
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
		if e != nil || json.Unmarshal(data, &record) != nil ||
			!deviceID(record.ID) || file.Name() != record.ID+".json" || record.Scope == "" ||
			record.Revision != 0 && record.Rights == nil ||
			!validName(record.Peers[0].Name) || !validName(record.Peers[1].Name) ||
			record.Peers[0].Proof == record.Peers[1].Proof {
			return errors.New("invalid device record")
		}
		d.entries[record.ID] = &deviceEntry{deviceRecord: record, codeRequired: true}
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

func (e *deviceEntry) peerSide(token string) (int, bool) {
	for i, peer := range e.Peers {
		if matches(peer.Proof, token) {
			return i, true
		}
	}
	return 0, false
}

func (e *deviceEntry) markSeen(side int, now time.Time) {
	if side == hostSide && (e.hostSince.IsZero() || now.Sub(e.seen[hostSide]) >= onlineWindow) {
		e.hostSince = now
	}
	e.seen[side] = now
}

func (e *deviceEntry) view(now time.Time) deviceView {
	return deviceView{
		ID: e.ID, Rights: e.rights(), Revision: e.Revision, Created: e.Created,
		Host: e.Peers[hostSide].Name, Viewer: e.Peers[viewerSide].Name,
		HostOnline: now.Sub(e.seen[hostSide]) < onlineWindow, ViewerOnline: now.Sub(e.seen[viewerSide]) < onlineWindow,
	}
}

// Both participants must independently opt in while their original one-time
// room is live. A single side timing out leaves no persistent device record.
func (g *gateway) bind(r *http.Request, in deviceInput, login [32]byte, scope string) (int, any) {
	if !validName(in.Name) || !validProof(in.Token) || in.Role != "host" && in.Role != "viewer" {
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
	me := g.bookIdentity(login, scope)
	g.mu.Unlock()
	if reg.complete || reg.peers[side].Name != "" {
		return 409, nil
	}
	reg.peers[side] = member{Name: in.Name, Proof: digest(in.Token), Install: me.install}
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
		if p.invitation != nil {
			v.HostIndex = p.invitation.index
		}
		if v.Peers[0].Proof == v.Peers[1].Proof || d.save(v) != nil {
			reg.peers[side] = member{}
			return 500, nil
		}
		now := time.Now()
		entry := &deviceEntry{deviceRecord: v, seen: [2]time.Time{now, now}, hostSince: now}
		g.mu.Lock()
		if viewer := g.login.leases[p.viewerLogin]; viewer != nil {
			entry.viewerDevice = viewer.device
		}
		host := g.bookIdentity(p.hostLogin, scope)
		viewer := g.bookIdentity(p.viewerLogin, scope)
		g.mu.Unlock()
		d.entries[v.ID] = entry
		reg.complete = true
		close(reg.ready)
		// Both authenticated endpoints have now supplied their display names.
		d.recordPair(host, viewer, v, p.firstJoin)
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
	e.code = deviceCode{}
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
