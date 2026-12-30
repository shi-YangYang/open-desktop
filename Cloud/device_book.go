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
	"slices"
	"strings"
	"time"

	"spark-sharkode/internal/devicebook"
	"spark-sharkode/internal/paircode"
)

type bookIdentity struct{ owner, install string }
type bookTarget struct{ id, install, name string }

type bookEntry struct {
	devicebook.Note
	Name    string `json:"name"`
	Install string `json:"install,omitempty"`
}

type accountBook map[string]bookEntry

// Immutable until a successful save. Rebuild the order only on writes or
// cold loads; an eviction or restart just forces one full history refresh.
type bookSnapshot struct {
	entries accountBook
	keys    []string
	version string
}

func indexBook(book accountBook) bookSnapshot {
	return bookSnapshot{entries: book, keys: slices.Sorted(maps.Keys(book)), version: secret()}
}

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
	if book := d.books[owner].entries; book != nil {
		return book, nil
	}
	book := make(accountBook)
	data, err := os.ReadFile(d.bookFile(owner))
	if err == nil {
		if len(data) > 128<<10 || json.Unmarshal(data, &book) != nil || book == nil || len(book) > devicebook.Limit {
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
	d.books[owner] = indexBook(book)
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
		if _, exists := book[key]; !exists && len(book) >= devicebook.Limit {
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
	return d.saveBook(owner, next)
}

func (d *directory) saveBook(owner string, next accountBook) error {
	file := d.bookFile(owner)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	if err := saveJSON(file, next); err != nil {
		return err
	}
	d.books[owner] = indexBook(next)
	return nil
}

// Apply a group operation as one account snapshot, not N independent edits.
// A note can change on another client while the dialog is open. Only compare
// group membership, and take other fields from the latest committed entry.
func (g *gateway) editDeviceGroup(w http.ResponseWriter, r *http.Request) {
	var in devicebook.GroupEdit
	if !readOne(http.MaxBytesReader(w, r.Body, 8192), &in) || !in.Normalize() {
		w.WriteHeader(400)
		return
	}
	members := make(map[string]bool, len(in.Members))
	for _, k := range in.Members {
		if !validProof(k) || members[k] {
			w.WriteHeader(400)
			return
		}
		members[k] = true
	}
	d := &g.registry
	d.mu.Lock()
	defer d.mu.Unlock()
	g.mu.Lock()
	me := g.bookIdentity(digest(r.Header.Get("X-Spark-Session")), g.scope())
	allowed := me.owner != "" && !g.draining
	g.mu.Unlock()
	if !allowed {
		w.WriteHeader(403)
		return
	}
	book, err := d.openBook(me.owner)
	if err != nil {
		w.WriteHeader(500)
		return
	}
	destinationExists := false
	for k, item := range book {
		if (item.Group == in.From) != members[k] {
			w.WriteHeader(409)
			return
		}
		if in.To != "" && item.Group == in.To {
			destinationExists = true
		}
	}
	if destinationExists != (in.Mode == "merge") {
		w.WriteHeader(409)
		return
	}
	next := maps.Clone(book)
	for k := range members {
		item, ok := book[k]
		if !ok {
			w.WriteHeader(409)
			return
		}
		item.Group = in.To
		next[k] = item
	}
	if err := d.saveBook(me.owner, next); err != nil {
		w.WriteHeader(500)
		return
	}
	w.WriteHeader(204)
}

func (d *directory) withBook(me bookIdentity, rows []deviceView, historyTag string) (int, any) {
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
	// A share starting or stopping changes which records belong in history
	// even if the book itself has not changed. Include that in the tag.
	snapshot := d.books[me.owner]
	const (
		saved = 1
		self  = 2
	)
	var roles [devicebook.Limit]byte
	count := 0
	for i, key := range snapshot.keys {
		if seen[key] {
			continue
		}
		count++
		roles[i] = saved
		if book[key].Install == me.install || local[key] {
			roles[i] = self
		}
	}
	if count == 0 {
		return 200, rows
	}
	page := devicebook.Presence[deviceView]{Rows: rows}
	if historyTag != "" {
		page.Tag = bookID(snapshot.version, string(roles[:len(snapshot.keys)]))
		if historyTag == page.Tag {
			return 200, page
		}
		page.Records = make([]devicebook.Record, 0, count)
	}
	for i, key := range snapshot.keys {
		if roles[i] == 0 {
			continue
		}
		item := book[key]
		if historyTag != "" {
			page.Records = append(page.Records, devicebook.Record{BookKey: key, Host: item.Name, Self: roles[i] == self, Note: item.Note})
			continue
		}
		role := "saved"
		if roles[i] == self {
			role = "self"
		}
		rows = append(rows, deviceView{Role: role, Host: item.Name, BookKey: key, Note: item.Note})
	}
	if historyTag != "" {
		return 200, page
	}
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
