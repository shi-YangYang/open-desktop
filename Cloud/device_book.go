package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"spark-sharkode/internal/devicebook"
	"spark-sharkode/internal/paircode"
)

// Each signed-in installation can hold 16 bindings. Leave room for history
// on top of five full installations, but never evict a user's labels.
const bookLimit = 96

type bookIdentity struct{ owner, install string }
type bookTarget struct{ id, install, name string }

type bookEntry struct {
	devicebook.Note
	Name    string `json:"name"`
	Install string `json:"install,omitempty"`
}

type accountBook map[string]bookEntry

func bookID(namespace, value string) string {
	sum := digest(namespace + "\x00" + value)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// Called with gateway.mu. The user digest was verified by DingTalk and
// already includes CorpId. Neither identity ever comes from the edit body.
func (g *gateway) bookIdentity(login [32]byte, scope string) bookIdentity {
	l := g.login.leases[login]
	if !g.login.policy.Enabled || l == nil || l.account == [32]byte{} || l.device == [32]byte{} || !time.Now().Before(l.expires) {
		return bookIdentity{}
	}
	return bookIdentity{
		owner:   bookID(scope+"/user", string(l.account[:])),
		install: bookID(scope+"/install", string(l.device[:])),
	}
}

// A numbered computer keeps its private host index through code rotation,
// re-login and a new binding from another phone. Keep the fallback stable
// while a pre-upgrade peer is offline; key() also matches its installation.
func (v deviceRecord) target(side int) bookTarget {
	peer := v.Peers[1-side]
	id := deviceRoles[side] + ":" + v.ID
	if side == viewerSide && v.HostIndex != "" {
		id = "host:" + v.HostIndex
	}
	return bookTarget{id, peer.Install, peer.Name}
}

func (g *gateway) sharedTarget(p *pairing, name string) bookTarget {
	host := g.bookIdentity(p.hostLogin, g.scope())
	return bookTarget{"host:" + p.invitation.index, host.install, name}
}

// Use the existing entry if the same installation changes roles. Only an
// opaque per-account key is sent to the client, never a global device ID.
func (book accountBook) key(owner string, target bookTarget) string {
	key := bookID(owner, target.id)
	if _, ok := book[key]; !ok && target.install != "" {
		for k, item := range book {
			if item.Install == target.install {
				return k
			}
		}
	}
	return key
}

func (d *directory) bookFile(owner string) string {
	return filepath.Join(d.root, "books", owner+".json")
}

// directory.mu serializes snapshots and edits. No disk I/O under gateway.mu.
// A missing file is a new account; an unreadable file must not be overwritten.
func (d *directory) openBook(owner string) (accountBook, error) {
	if book := d.books[owner]; book != nil {
		return book, nil
	}
	book := make(accountBook)
	data, err := os.ReadFile(d.bookFile(owner))
	if err == nil {
		if len(data) > 128<<10 || json.Unmarshal(data, &book) != nil || book == nil || len(book) > bookLimit {
			return nil, errors.New("invalid device book")
		}
		for k, entry := range book {
			if !validProof(k) || !validName(entry.Name) || !entry.Normalize() || entry.LastConnected < 0 {
				return nil, errors.New("invalid device note")
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	// Bound memory even if many different users sign in over the relay's lifetime.
	if len(d.books) >= 512 {
		clear(d.books)
	}
	d.books[owner] = book
	return book, nil
}

var bookFull = errors.New("device book full")

func (d *directory) putNote(owner string, book accountBook, key string, item bookEntry) error {
	if book[key] == item {
		return nil
	}
	// Publish a new snapshot only after the atomic rename succeeds. A full
	// disk must not expose an uncommitted change on the next presence call.
	next := maps.Clone(book)
	if item == (bookEntry{}) {
		delete(next, key)
	} else {
		if _, exists := book[key]; !exists && len(book) >= bookLimit {
			var oldest string
			for k, entry := range book {
				if entry.Labels == (devicebook.Labels{}) && (oldest == "" || entry.LastConnected < book[oldest].LastConnected) {
					oldest = k
				}
			}
			if oldest == "" {
				return bookFull
			}
			delete(next, oldest)
		}
		next[key] = item
	}
	file := d.bookFile(owner)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	if err := saveJSON(file, next); err != nil {
		return err
	}
	d.books[owner] = next
	return nil
}

func (d *directory) withBook(me bookIdentity, rows []deviceView) (int, any) {
	book, err := d.openBook(me.owner)
	if err != nil {
		return 500, nil
	}
	seen := make(map[string]bool, len(rows))
	local := make(map[string]bool)
	for i := range rows {
		row := &rows[i]
		target := row.target
		if row.Role != "share" {
			side := viewerSide
			if row.Role == "host" {
				side = hostSide
			}
			e := d.entries[row.ID]
			// Older bindings have no installation tag. Only the party that
			// proved this side may supply it, never the opposite client.
			if e.Peers[side].Install == "" {
				v := e.deviceRecord
				v.Peers[side].Install = me.install
				if d.save(v) == nil {
					e.deviceRecord = v
				}
			}
			target = e.target(side)
			local[book.key(me.owner, e.target(1-side))] = true
		}
		row.BookKey = book.key(me.owner, target)
		row.Note = book[row.BookKey].Note
		seen[row.BookKey] = true
	}
	// Fresh installs see their account history even without a local binding.
	// These rows have no number, role proof, rights, presence or grant.
	first := len(rows)
	for key, item := range book {
		if seen[key] {
			continue
		}
		role := "saved"
		if item.Install == me.install || local[key] {
			// Keep the same history even when all labels are cleared. The
			// client folds this into its local row, never a connection button.
			role = "self"
		}
		rows = append(rows, deviceView{Role: role, Host: item.Name, BookKey: key, Note: item.Note})
	}
	saved := rows[first:]
	sort.Slice(saved, func(i, j int) bool { return saved[i].BookKey < saved[j].BookKey })
	return 200, rows
}

func (g *gateway) editDeviceNote(w http.ResponseWriter, r *http.Request) {
	var in devicebook.Request
	if !readOne(http.MaxBytesReader(w, r.Body, 2048), &in) || !in.Normalize() ||
		(in.Before != nil && !in.Before.Normalize()) || (in.Key != "" && !validProof(in.Key)) ||
		(in.ID != "" && !deviceID(in.ID)) || (in.Number != "" && (!paircode.Number(in.Number) || in.ID != "")) ||
		(in.ImportAt != nil && (in.ID == "" || in.Key == "" || in.Before == nil || *in.Before != (devicebook.Labels{}))) {
		w.WriteHeader(400)
		return
	}
	d := &g.registry
	d.mu.Lock()
	defer d.mu.Unlock()
	login := digest(r.Header.Get("X-Spark-Session"))
	g.mu.Lock()
	scope := g.scope()
	me := g.bookIdentity(login, scope)
	if me.owner == "" || g.draining {
		g.mu.Unlock()
		w.WriteHeader(403)
		return
	}
	var target bookTarget
	if in.Number != "" {
		row := g.waitingShares(login, time.Now(), true, nil)[in.Number]
		target = row.target
	}
	g.mu.Unlock()
	if in.ID != "" {
		e := d.entries[in.ID]
		proof, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if e == nil || e.Scope != scope || !bearer {
			w.WriteHeader(410)
			return
		}
		side, ok := e.peerSide(proof)
		if !ok {
			w.WriteHeader(410)
			return
		}
		target = e.target(side)
		if in.ImportAt != nil {
			// An old client clock cannot manufacture a future connection
			// or one predating the verified pairing.
			*in.ImportAt = min(time.Now().Unix(), max(e.Created.Unix(), *in.ImportAt))
		}
	}
	book, err := d.openBook(me.owner)
	if err != nil {
		w.WriteHeader(500)
		return
	}
	key := in.Key
	if in.Number != "" || in.ID != "" {
		expected := book.key(me.owner, target)
		if key == "" && in.ID != "" && in.Before == nil {
			key = expected // direct native edit with a verified binding
		}
		if target.id == "" || in.Remove || key != expected {
			w.WriteHeader(410)
			return
		}
	}
	note, exists := book[key]
	if target.id == "" && !exists {
		w.WriteHeader(410)
		return
	}
	if target.id != "" {
		note.Name = target.name
		if target.install != "" {
			note.Install = target.install
		}
	}
	if in.ImportAt != nil {
		if note.Labels != (devicebook.Labels{}) {
			w.WriteHeader(409)
			return
		}
		note.LastConnected = max(note.LastConnected, *in.ImportAt)
	}
	labels, ok := in.Merge(note.Labels)
	if !ok || (in.Remove && (in.Before == nil || note.Labels != *in.Before)) {
		w.WriteHeader(409)
		return
	}
	note.Labels = labels
	if in.Remove || note.Note == (devicebook.Note{}) {
		note = bookEntry{}
	}
	if err = d.putNote(me.owner, book, key, note); err == bookFull {
		w.WriteHeader(429)
	} else if err != nil {
		w.WriteHeader(500)
	} else {
		w.WriteHeader(204)
	}
}

func (d *directory) recordConnection(owner string, target bookTarget, when int64) {
	if owner == "" || d.root == "" {
		return
	}
	book, err := d.openBook(owner)
	if err == nil {
		key := book.key(owner, target)
		note := book[key]
		if when < note.LastConnected {
			return
		}
		note.Name, note.LastConnected = target.name, when
		if target.install != "" {
			note.Install = target.install
		}
		err = d.putNote(owner, book, key, note)
	}
	if err != nil {
		log.Print("failed to persist device history")
	}
}

func (d *directory) recordPair(host, viewer bookIdentity, v deviceRecord, when int64) {
	d.recordConnection(viewer.owner, v.target(viewerSide), when)
	// One same-account connection has one destination. A third installation
	// should not see the initiating phone as a second recent computer.
	if host.owner != viewer.owner {
		d.recordConnection(host.owner, v.target(hostSide), when)
	}
}

// Called under gateway.mu exactly when both authorized sockets first join.
// Retries, cancelled requests and presence polls must not bump recency.
func (g *gateway) rememberPair(p *pairing) {
	if !g.login.policy.Enabled || p.joins != 1 || g.registry.root == "" {
		return
	}
	scope := g.scope()
	host, viewer := g.bookIdentity(p.hostLogin, scope), g.bookIdentity(p.viewerLogin, scope)
	id, when := p.approvalDevice(), p.firstJoin
	var shared bookTarget
	if p.invitation != nil {
		name := p.invitation.name
		if name == "" || host.owner != viewer.owner {
			name = "电脑"
		}
		shared = bookTarget{"host:" + p.invitation.index, host.install, name}
	}
	// Do not put storage latency on the first frame or acquire directory.mu
	// in reverse order. Shutdown waits for this write like other requests.
	g.inFlight.Go(func() {
		d := &g.registry
		d.mu.Lock()
		defer d.mu.Unlock()
		if e := d.entries[id]; e != nil && e.Scope == scope {
			d.recordPair(host, viewer, e.deviceRecord, when)
		} else if shared.id != "" {
			d.recordConnection(viewer.owner, shared, when)
		}
	})
}
