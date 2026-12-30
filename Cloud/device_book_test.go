package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"spark-sharkode/Session"
	"spark-sharkode/internal/devicebook"
)

func bookClient(t *testing.T, endpoint, token string) *session.Account {
	t.Helper()
	a := session.NewAccount()
	t.Cleanup(a.Close)
	sum := sha256.Sum256([]byte(endpoint))
	a.SetLoginStore(testLoginStore{base64.RawURLEncoding.EncodeToString(sum[:]): token})
	if !strings.Contains(a.Action("connect", endpoint), `"phase":"ready"`) {
		t.Fatal("book client login")
	}
	return a
}

func bookRows(t *testing.T, a *session.Account) []deviceView {
	t.Helper()
	raw, err := a.Devices()
	var rows []deviceView
	if err != nil || json.Unmarshal([]byte(raw), &rows) != nil {
		t.Fatal("device list", err)
	}
	return rows
}

func findNote(t *testing.T, a *session.Account, role, key string) deviceView {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		for _, row := range bookRows(t, a) {
			if row.Role == role && (key == "" || row.BookKey == key) {
				return row
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("missing %s note", role)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func changeNote(a *session.Account, row deviceView, next devicebook.Labels) error {
	body, _ := json.Marshal(devicebook.Edit{Key: row.BookKey, Labels: next, Before: &row.Labels})
	return a.EditDeviceNote(row.ID, string(body))
}

func TestAccountDeviceBook(t *testing.T) {
	c := newLoginTest(t)
	c.enable()
	f := numberedClients(t, c)
	thirdToken, strangerToken := c.authorize("granted"), c.authorize("another")
	desktop := bookClient(t, f.srv.URL, thirdToken)
	other := bookClient(t, f.srv.URL, strangerToken)

	host, err := f.host.OpenNamedShare(f.srv.URL, "", "", "办公室")
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	shared := findNote(t, f.viewer, "share", "")
	if !validProof(shared.BookKey) || shared.LastConnected != 0 {
		t.Fatal("invalid discovery")
	}
	key := shared.BookKey
	favorite := devicebook.Labels{Alias: "剪辑台", Group: "工作", Favorite: true}
	if err = changeNote(f.viewer, shared, favorite); err != nil {
		t.Fatal(err)
	}
	pc := findNote(t, desktop, "share", key)
	if pc.Labels != favorite || pc.LastConnected != 0 {
		t.Fatal("phone edit not reflected on computer")
	}
	if self := findNote(t, f.host, "self", key); self.Labels != favorite || self.HostOnline || self.Rights.Enabled {
		t.Fatal("local annotation created a remote target")
	}
	if rows := bookRows(t, other); len(rows) != 0 {
		t.Fatal("another DingTalk user saw a private share or history")
	}
	if err = changeNote(other, pc, devicebook.Labels{}); err == nil {
		t.Fatal("other account changed a share")
	}
	c.call("POST", "/v1/enroll/device-note", `{"bookKey":"`+key+`","favorite":true}`, "", "", nil, 403)
	c.call("POST", "/v1/enroll/device-note", `{"bookKey":"`+key+`","lastConnected":42}`, "", thirdToken, nil, 400)
	c.call("POST", "/v1/enroll/device-note", `{"bookKey":"`+key+`","alias":"x\ny"}`, "", thirdToken, nil, 400)

	// A real encrypted join establishes recency; a failed attempt cannot.
	if _, err = f.viewer.OpenNumber(host.DeviceNumber(), "0000"); err == nil {
		t.Fatal("bad password")
	}
	if findNote(t, desktop, "share", key).LastConnected != 0 {
		t.Fatal("failed join updated history")
	}
	link, err := f.viewer.OpenNumber(host.DeviceNumber(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer link.Close()
	next(t, host, "connected")
	next(t, link, "connected")
	done := make(chan error, 1)
	go func() { done <- f.host.BindDevice(host, "办公室") }()
	if err = f.viewer.BindDevice(link, "手机"); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	phone := findNote(t, f.viewer, "viewer", key)
	saved := findNote(t, desktop, "saved", key)
	if rows := bookRows(t, desktop); len(rows) != 1 {
		t.Fatal("a single connection also listed the initiating phone")
	}
	if saved.Labels != favorite || saved.LastConnected == 0 || phone.Note != saved.Note ||
		saved.Rights.Enabled || saved.HostOnline || saved.CanReturn || saved.Number != "" || saved.Connected {
		t.Fatal("history was lost or granted access")
	}
	if _, err := desktop.RequestDevice(saved.ID); err == nil {
		t.Fatal("history became a binding")
	}
	if err = changeNote(other, saved, devicebook.Labels{}); err == nil {
		t.Fatal("other account changed history")
	}
	c.call("POST", "/v1/enroll/device-note", `{"id":"`+phone.ID+`","favorite":false}`, secret(), thirdToken, nil, 410)
	// Two editors were opened before either saved. Independent fields merge.
	fromDesktop, fromPhone := favorite, favorite
	fromDesktop.Group = "家庭"
	fromPhone.Alias = "客厅电脑"
	if err = changeNote(desktop, saved, fromDesktop); err != nil {
		t.Fatal(err)
	}
	if err = changeNote(f.viewer, phone, fromPhone); err != nil {
		t.Fatal(err)
	}
	merged := findNote(t, desktop, "saved", key)
	if merged.Alias != "客厅电脑" || merged.Group != "家庭" || !merged.Favorite || merged.LastConnected != saved.LastConnected {
		t.Fatal("concurrent field lost or recency changed")
	}
	fromDesktop.Group = "旧值"
	if err = changeNote(desktop, saved, fromDesktop); err == nil {
		t.Fatal("stale write clobbered a concurrent change")
	}

	link.Close()
	next(t, host, "offline")
	next(t, host, "ended")
	host.Close()
	nextHost, err := f.host.OpenNamedShare(f.srv.URL, "", "", "改名后")
	if err != nil {
		t.Fatal(err)
	}
	defer nextHost.Close()
	again := findNote(t, desktop, "share", key)
	if again.Note != merged.Note || again.Host != "改名后" {
		t.Fatal("sharing replaced preferences")
	}
	for _, row := range bookRows(t, desktop) {
		if row.BookKey == key && row.Role == "saved" {
			t.Fatal("duplicate saved row")
		}
	}
	if err = changeNote(desktop, again, devicebook.Labels{}); err != nil {
		t.Fatal(err)
	}
	if cleared := findNote(t, f.viewer, "viewer", key); cleared.Labels != (devicebook.Labels{}) || cleared.LastConnected != merged.LastConnected {
		t.Fatal("clear did not sync or removed history")
	}
	if local := findNote(t, f.host, "self", key); local.LastConnected != merged.LastConnected || local.Labels != (devicebook.Labels{}) {
		t.Fatal("the local computer lost its account history when the labels were cleared")
	}
	// The second controller has a different binding ID for this computer.
	// Both must address the original account record, not a new copy.
	second, err := desktop.OpenNumber(nextHost.DeviceNumber(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	next(t, nextHost, "connected")
	next(t, second, "connected")
	go func() { done <- f.host.BindDevice(nextHost, "改名后") }()
	if err = desktop.BindDevice(second, "另一台电脑"); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	secondRow := findNote(t, desktop, "viewer", key)
	if secondRow.ID == phone.ID || len(bookRows(t, desktop)) != 1 {
		t.Fatal("a new binding duplicated the same destination")
	}
	if err = changeNote(desktop, secondRow, favorite); err != nil {
		t.Fatal(err)
	}
	if got := findNote(t, f.viewer, "viewer", key); got.Labels != favorite || got.LastConnected != secondRow.LastConnected {
		t.Fatal("edits and history diverged across bindings")
	}
	// Old clients never opt in. Publishing extra rows could erase their bindings.
	if old := c.call("POST", "/v1/enroll/presence", `{"proofs":[]}`, "", thirdToken, nil, 200); strings.TrimSpace(old.Body.String()) != "[]" {
		t.Fatal("history leaked to legacy clients")
	}
	c.call("POST", "/v1/auth/logout", "", thirdToken, "", nil, 204)
	c.call("POST", "/v1/enroll/device-note", `{"bookKey":"`+key+`"}`, "", thirdToken, nil, 403)
	t.Log("TLS + WebSocket: same-account discovery, pairing, fresh install, conflict, clear, isolation and logout")
}

func TestAccountGroupEdit(t *testing.T) {
	c := newLoginTest(t)
	c.enable()
	f := numberedClients(t, c)
	token, foreign := c.authorize("granted"), c.authorize("another")
	g := f.g
	g.mu.Lock()
	owner := g.bookIdentity(digest(token), g.scope()).owner
	g.mu.Unlock()
	d := &g.registry
	// A full book, including offline entries, must fit into one request.
	book := accountBook{}
	change := devicebook.GroupEdit{From: "工作", To: "机房", Mode: "rename"}
	for i := range devicebook.Limit {
		key := secret()
		change.Members = append(change.Members, key)
		book[key] = bookEntry{Name: "电脑", Note: devicebook.Note{
			Labels:        devicebook.Labels{Alias: "同名", Group: change.From, Favorite: i%2 == 0},
			LastConnected: int64(100 + i),
		}}
	}
	if err := d.saveBook(owner, book); err != nil {
		t.Fatal(err)
	}
	body := func(edit devicebook.GroupEdit) string {
		raw, err := json.Marshal(edit)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	post := func(edit devicebook.GroupEdit, login string, status int) {
		t.Helper()
		c.call("POST", "/v1/enroll/device-group", body(edit), "", login, nil, status)
	}
	post(change, "", 403)
	post(change, foreign, 409)
	bad := change
	bad.Members = []string{change.Members[0], change.Members[0]}
	post(bad, token, 400)
	bad = change
	bad.To = ""
	post(bad, token, 400) // Clearing a name alone must not dissolve a group.
	bad.To = "1234567890123"
	post(bad, token, 400)
	first := findNote(t, f.viewer, "saved", change.Members[0])
	updated := first.Labels
	updated.Group = "个人"
	if err := changeNote(f.viewer, first, updated); err != nil {
		t.Fatal(err)
	}
	post(change, token, 409) // A device moved since the group editor opened.
	change.Members = change.Members[1:]
	bad = change
	bad.To = "个人"
	post(bad, token, 409) // Never turn a rename into an implicit merge.
	second := findNote(t, f.viewer, "saved", change.Members[0])
	if second.Group != "工作" {
		t.Fatal("stale group edit changed some devices")
	}
	updated = second.Labels
	updated.Alias, updated.Favorite = "新备注", true
	if err := changeNote(f.viewer, second, updated); err != nil {
		t.Fatal(err)
	}
	if err := f.host.EditDeviceGroup(body(change)); err != nil {
		t.Fatal(err)
	}
	updated.Group = "机房"
	if row := findNote(t, f.viewer, "saved", second.BookKey); row.Labels != updated || row.LastConnected != second.LastConnected {
		t.Fatal("rename overwrote a concurrent edit or the connection time")
	}
	change.From, change.To, change.Mode = "机房", "个人", "merge"
	if err := f.viewer.EditDeviceGroup(body(change)); err != nil {
		t.Fatal(err)
	}
	change.From, change.To, change.Mode = "个人", "", "dissolve"
	change.Members = append(change.Members, first.BookKey)
	if err := f.host.EditDeviceGroup(body(change)); err != nil {
		t.Fatal(err)
	}
	d.mu.Lock()
	delete(d.books, owner) // Force the next read to use persisted records.
	d.mu.Unlock()
	rows := bookRows(t, f.viewer)
	if len(rows) != devicebook.Limit {
		t.Fatal("dissolving a group removed devices")
	}
	for _, row := range rows {
		want := book[row.BookKey].Note
		if row.BookKey == second.BookKey {
			want.Labels = updated
		}
		want.Group = ""
		if row.Note != want || row.Role != "saved" || row.Rights.Enabled {
			t.Fatal("group change affected unrelated properties")
		}
	}
}

func TestDeviceHistoryProjection(t *testing.T) {
	g := newGateway("test-owner")
	if err := g.loadDevices(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	d := &g.registry
	me := bookIdentity{owner: secret(), install: secret()}
	key := bookID(me.owner, "computer")
	if err := d.saveBook(me.owner, accountBook{
		key:      {Name: "电脑"},
		secret(): {Name: "手机", Install: me.install},
	}); err != nil {
		t.Fatal(err)
	}
	read := func(tag string, live ...deviceView) devicebook.Presence[deviceView] {
		t.Helper()
		_, result := d.withBook(me, append([]deviceView{}, live...), tag)
		page, ok := result.(devicebook.Presence[deviceView])
		if !ok {
			t.Fatal("missing history response")
		}
		return page
	}
	_, legacy := d.withBook(me, []deviceView{}, "")
	if rows, ok := legacy.([]deviceView); !ok || len(rows) != 2 {
		t.Fatal("legacy client did not receive a complete array")
	}
	full := read("1")
	share := deviceView{Role: "share", Host: "电脑", Sharing: true, Number: "123456789", target: bookTarget{id: "computer"}}
	active := read(full.Tag, share)
	if active.Tag == full.Tag || len(active.Records) != 1 || !active.Records[0].Self || active.Rows[0].BookKey != key {
		t.Fatal("a shared computer was duplicated or the local record was lost")
	}
	share.Number = "987654321"
	next := read(active.Tag, share)
	if next.Tag != active.Tag || len(next.Records) != 0 || len(next.Rows) != 1 || next.Rows[0].Number != share.Number {
		t.Fatal("unchanged history hid a live code change")
	}
	stopped := read(next.Tag)
	if len(stopped.Records) != 2 || len(stopped.Rows) != 0 {
		t.Fatal("stopping a share did not restore the history row")
	}
	me.install = secret()
	if other := read(stopped.Tag); other.Tag == stopped.Tag || len(other.Records) != 2 || other.Records[0].Self || other.Records[1].Self {
		t.Fatal("a different installation inherited the local row")
	}
}

func TestAccountBookFailedWrite(t *testing.T) {
	g := newGateway("test-owner")
	if err := g.loadDevices(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	d := &g.registry
	owner, key := secret(), secret()
	book, err := d.openBook(owner)
	if err != nil {
		t.Fatal(err)
	}
	// A directory in place of the destination makes the final rename fail
	// even when the test is running as an administrator.
	if err = os.MkdirAll(d.bookFile(owner), 0700); err != nil {
		t.Fatal(err)
	}
	if err = d.putNote(owner, book, key, bookEntry{Name: "Mac", Note: devicebook.Note{LastConnected: 1}}); err == nil {
		t.Fatal("a failed save was acknowledged")
	}
	if cached, err := d.openBook(owner); err != nil || len(cached) != 0 {
		t.Fatal("uncommitted history became visible")
	}
}

// Drive the real presence/heartbeat handlers on a virtual clock. A cold
// directory midway through the run must reload data without any live lease
// or credentials in the account book.
func TestAccountBookFiveHours(t *testing.T) {
	root := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		const desktop, phone = "desktop", "phone"
		user := digest("ding:owner")
		open := func() *gateway {
			g := newGateway("test-owner")
			g.login.policy = loginPolicy{Enabled: true, CorpID: testCorp}
			if err := g.loadDevices(root); err != nil {
				t.Fatal(err)
			}
			for _, token := range []string{desktop, phone} {
				g.login.leases[digest(token)] = &lease{account: user, device: digest(token), expires: time.Now().Add(leaseWindow), timer: time.NewTimer(leaseWindow)}
			}
			return g
		}
		g := open()
		id, proof := uuid.NewString(), secret()
		record := deviceRecord{Scope: g.scope(), ID: id, HostIndex: secret(), Created: time.Now(),
			Peers: [2]member{{Name: "Mac", Proof: digest(secret())}, {Name: "Android", Proof: digest(proof)}}}
		if err := g.registry.save(record); err != nil {
			t.Fatal(err)
		}
		g.registry.entries[id] = &deviceEntry{deviceRecord: record}
		owner := g.bookIdentity(digest(phone), record.Scope).owner
		g.registry.recordConnection(owner, record.target(viewerSide), start.Unix())
		key := bookID(owner, record.target(viewerSide).id)
		book := maps.Clone(g.registry.books[owner].entries)
		for i := 1; i < devicebook.Limit; i++ {
			book[secret()] = bookEntry{Name: "办公室电脑", Note: devicebook.Note{
				Labels:        devicebook.Labels{Group: "已归档", Favorite: i%2 == 0},
				LastConnected: start.Unix() - int64(i),
			}}
		}
		if err := g.registry.saveBook(owner, book); err != nil {
			t.Fatal(err)
		}
		var responseBytes, reused int
		caches := map[string]devicebook.History{}
		h := g.handler()
		post := func(op, token, bearer string, body any) []byte {
			t.Helper()
			data, _ := json.Marshal(body)
			req := httptest.NewRequest(http.MethodPost, "/v1/"+op, strings.NewReader(string(data)))
			req.Header.Set("X-Spark-Session", token)
			req.Header.Set(devicebook.Header, "1")
			if op == "enroll/presence" {
				req.Header.Set(devicebook.HistoryHeader, cmp.Or(caches[token].Tag, "1"))
			}
			if bearer != "" {
				req.Header.Set("Authorization", "Bearer "+bearer)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code < 200 || w.Code >= 300 {
				t.Fatalf("%s %d", op, w.Code)
			}
			return w.Body.Bytes()
		}
		read := func(token string) deviceView {
			input := deviceInput{}
			if token == phone {
				input.Proofs = []deviceProof{{ID: id, Token: proof}}
			}
			data := post("enroll/presence", token, "", input)
			responseBytes += len(data)
			var page devicebook.Presence[deviceView]
			if json.Unmarshal(data, &page) != nil || page.Rows == nil {
				t.Fatal("invalid presence")
			}
			if page.Tag != "" && len(page.Records) == 0 {
				reused++
			}
			if !page.Restore(caches[token]) || len(page.Rows)+len(page.Records) != devicebook.Limit {
				t.Fatal("incomplete directory")
			}
			caches[token] = page.History
			for _, row := range page.Rows {
				if row.BookKey == key {
					return row
				}
			}
			for _, item := range page.Records {
				if item.BookKey == key && !item.Self && token == desktop {
					return deviceView{Role: "saved", BookKey: key, Note: item.Note}
				}
			}
			t.Fatal("missing account row")
			return deviceView{}
		}
		want := devicebook.Note{LastConnected: start.Unix()}
		for i := 1; i <= 3000; i++ {
			time.Sleep(6 * time.Second)
			if i == 1500 {
				g = open()
				h = g.handler()
			}
			if i%50 == 0 {
				for _, token := range []string{phone, desktop} {
					post("auth/heartbeat", "", token, nil)
				}
			}
			if i%125 == 0 {
				next := devicebook.Labels{Alias: "工作站", Group: time.Now().Format("15:04"), Favorite: !want.Favorite}
				req := devicebook.Request{Edit: devicebook.Edit{Key: key, Before: &want.Labels, Labels: next}}
				token, auth := desktop, ""
				if i%250 == 0 {
					req.ID, token, auth = id, phone, proof
				}
				post("enroll/device-note", token, auth, req)
				want.Labels = next
			}
			if i%250 == 0 {
				change := devicebook.GroupEdit{From: want.Group, To: "工作室", Members: []string{key}, Mode: "rename"}
				post("enroll/device-group", desktop, "", change)
				want.Group = change.To
			}
			for _, token := range []string{phone, desktop} {
				got := read(token)
				if got.Note != want || got.BookKey != key || (token == desktop && (got.Role != "saved" || got.Rights.Enabled)) {
					t.Fatalf("inconsistent snapshot at tick %d", i)
				}
			}
		}
		if elapsed := time.Since(start); elapsed != 5*time.Hour {
			t.Fatal("virtual duration", elapsed)
		}
		data, err := os.ReadFile(filepath.Join(root, "devices", "books", owner+".json"))
		if err != nil || strings.Contains(string(data), proof) || strings.Contains(string(data), record.HostIndex) || strings.Contains(string(data), id) {
			t.Fatal("book contains a binding or secret", err)
		}
		if reused < 5900 {
			t.Fatalf("unchanged history sent repeatedly, only %d hits", reused)
		}
		t.Logf("5 virtual hours: 96 records, 6000 presence reads, %d history hits, %d response body bytes, 120 heartbeats, 24 edits, 12 group renames, 1 cold restart", reused, responseBytes)
	})
}

// Old vault items have a relay and proof, but no authenticated account ID.
// Make the owner choose once, and never mix them into the next user's book.
func TestLegacyDeviceNoteImportAndAccountSwitch(t *testing.T) {
	c := newLoginTest(t)
	c.enable()
	f := numberedClients(t, c)
	id, proof := uuid.NewString(), secret()
	e := deviceRecord{Scope: f.g.scope(), ID: id, Created: time.Now().Add(-time.Hour), HostIndex: secret(),
		Peers: [2]member{{Name: "Workstation", Proof: digest(secret())}, {Name: "Phone", Proof: digest(proof)}}}
	f.g.registry.entries[id] = &deviceEntry{deviceRecord: e}
	hash := sha256.Sum256([]byte(f.srv.URL))
	server := base64.RawURLEncoding.EncodeToString(hash[:])
	vaultKey := "devices-notes-" + server
	binding, _ := json.Marshal([]map[string]string{{"role": "viewer", "id": id, "token": proof, "secret": secret()}})
	f.vv["devices-"+server] = string(binding)
	local := devicebook.Note{Labels: devicebook.Labels{Alias: "旧电脑", Group: "个人", Favorite: true}, LastConnected: time.Now().Add(-time.Minute).Unix()}
	raw, _ := json.Marshal(map[string]devicebook.Note{id: local})
	f.vv[vaultKey] = string(raw)
	initial, err := f.viewer.Devices()
	if err != nil || !strings.Contains(initial, `"canImport":true`) || strings.Contains(initial, local.Alias) || len(bookRows(t, f.host)) != 0 {
		t.Fatal("unattributed note was published or lost", err)
	}
	row := findNote(t, f.viewer, "viewer", "")
	body := `{"bookKey":"` + row.BookKey + `","before":{},"importLocal":true}`
	if err := f.viewer.EditDeviceNote(id, body); err != nil {
		t.Fatal(err)
	}
	got := findNote(t, f.host, "saved", row.BookKey)
	if got.Note != local || f.vv[vaultKey] != "" || f.vv["devices-"+server] != string(binding) {
		t.Fatal("incorrect migration")
	}
	f.viewer.Action("logout", "")
	f.vv[server] = c.authorize("another")
	if !strings.Contains(f.viewer.Action("connect", f.srv.URL), `"phase":"ready"`) {
		t.Fatal("second login")
	}
	other := findNote(t, f.viewer, "viewer", "")
	if other.Note != (devicebook.Note{}) || other.BookKey == row.BookKey {
		t.Fatal("account switch inherited the previous book")
	}
	if err = changeNote(f.viewer, row, devicebook.Labels{Alias: "stale"}); err == nil {
		t.Fatal("accepted edit from previous account")
	}
	if err = f.viewer.EditDevice(id, "新账号", "", false); err != nil {
		t.Fatal(err)
	}
	if findNote(t, f.host, "saved", row.BookKey).Note != local {
		t.Fatal("different user overwrote same binding")
	}
	// A saved row can clear its own history, not the independently held binding.
	remove, _ := json.Marshal(devicebook.Edit{Key: row.BookKey, Before: &got.Labels, Remove: true})
	if err = f.host.EditDeviceNote(got.ID, string(remove)); err != nil || len(bookRows(t, f.host)) != 0 {
		t.Fatal("cleared record returned", err)
	}
	if findNote(t, f.viewer, "viewer", other.BookKey).Alias != "新账号" {
		t.Fatal("removing own history affected another user")
	}
}
