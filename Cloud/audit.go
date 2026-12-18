package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"spark-sharkode/Session/devicepolicy"
)

const auditLimit = 512

// Only typed metadata. Never persist IPs, tokens, names, filenames, text,
// input events or bytes from the encrypted media and auxiliary channels.
type auditEvent struct {
	ID       uint64               `json:"id"`
	At       time.Time            `json:"at"`
	Actor    string               `json:"actor"`
	Tag      string               `json:"tag,omitempty"`
	Action   string               `json:"action"`
	Room     string               `json:"room,omitempty"`
	Binding  string               `json:"binding,omitempty"`
	Hours    int                  `json:"hours,omitempty"`
	Rights   *devicepolicy.Rights `json:"rights,omitempty"`
	Release  string               `json:"release,omitempty"`
	Reported bool                 `json:"reported,omitempty"`
}

type auditBook struct {
	file          string
	mu, write     sync.Mutex
	items         []auditEvent
	dirty, failed atomic.Bool
}

func (b *auditBook) open(dir string) error {
	b.file = filepath.Join(dir, "audit.json")
	info, err := os.Lstat(b.file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return errors.New("invalid audit log")
	}
	raw, err := os.ReadFile(b.file)
	if err != nil || json.Unmarshal(raw, &b.items) != nil || len(b.items) > auditLimit {
		return errors.New("unreadable audit log")
	}
	return nil
}

func (b *auditBook) add(e auditEvent) {
	if b.file == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	e.At = time.Now().UTC()
	e.ID = 1
	if n := len(b.items); n > 0 {
		e.ID = b.items[n-1].ID + 1
	}
	if len(b.items) >= auditLimit {
		b.items = b.items[1:]
	}
	b.items = append(b.items, e)
	b.dirty.Store(true)
}

// Called outside gateway and device locks on handler, expiry and shutdown
// boundaries. Atomic replacement prevents a partial row after a crash.
func (b *auditBook) flush() {
	if !b.dirty.Load() {
		return
	}
	b.write.Lock()
	defer b.write.Unlock()
	b.mu.Lock()
	if !b.dirty.Swap(false) {
		b.mu.Unlock()
		return
	}
	batch := slices.Clone(b.items)
	b.mu.Unlock()
	if err := saveJSON(b.file, batch); err != nil {
		b.dirty.Store(true)
		if !b.failed.Swap(true) {
			log.Print("审计记录暂时无法写入磁盘")
		}
		return
	}
	b.failed.Store(false)
}

func (a *console) audit(w http.ResponseWriter, r *http.Request) {
	b := &a.owner.history
	b.mu.Lock()
	rows := append([]auditEvent{}, b.items...)
	b.mu.Unlock()
	slices.Reverse(rows)
	respond(w, map[string]any{"events": rows, "limit": auditLimit, "writeError": b.failed.Load()})
}
func operatorTag(token string) string {
	v := digest("spark-sharkode/audit/v1/" + token)
	return hex.EncodeToString(v[:5])
}
func (a *console) record(r *http.Request, e auditEvent) {
	e.Actor = "admin"
	if c, err := r.Cookie(sessionCookie); err == nil {
		e.Tag = operatorTag(c.Value)
	}
	a.owner.history.add(e)
}
func (g *gateway) roomEvent(p *pairing, actor, action string) {
	g.history.add(auditEvent{Room: p.id, Binding: p.binding, Actor: actor, Action: action})
}

// First-use markers are advisory, not proof of delivery. Tie them to a
// currently live authenticated role and limit each to once per role and grant.
func (g *gateway) activity(w http.ResponseWriter, r *http.Request) {
	var in struct{ Device, Feature string }
	if !readOne(http.MaxBytesReader(w, r.Body, 256), &in) || !deviceID(in.Device) {
		w.WriteHeader(400)
		return
	}
	index := slices.Index([]string{"control", "clipboard", "file-offer", "file-verified", "sound"}, in.Feature)
	if index < 0 {
		w.WriteHeader(400)
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	p := g.devices[in.Device]
	if p == nil || p.room == nil || p.joins == 0 || !g.validPair(p) || !time.Now().Before(p.deadline()) {
		w.WriteHeader(410)
		return
	}
	side := hostSide
	if !authorized(r, p.host) {
		if !authorized(r, p.viewer) {
			w.WriteHeader(401)
			return
		}
		side = viewerSide
	}
	feature := in.Feature
	if feature == "file-offer" || feature == "file-verified" {
		feature = "files"
	}
	if feature == "control" && side != viewerSide || feature == "sound" && side != hostSide || p.binding != "" && !p.rights.Allows(feature) {
		w.WriteHeader(403)
		return
	}
	bit := uint32(1) << index
	if p.reported[side]&bit == 0 {
		p.reported[side] |= bit
		g.history.add(auditEvent{Actor: []string{"host", "viewer"}[side], Action: in.Feature, Room: p.id, Binding: p.binding, Reported: true})
	}
	w.WriteHeader(204)
}
