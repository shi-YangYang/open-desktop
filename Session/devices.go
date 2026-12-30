package session

import (
	"context"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"spark-sharkode/Session/devicepolicy"
	"spark-sharkode/internal/devicebook"
	"spark-sharkode/internal/paircode"
)

var noDevice = errors.New("设备未绑定或绑定已撤销，请重新配对")
var noVault = errors.New("无法使用本机安全存储，未保存绑定")

type deviceIdentity struct {
	Display string `json:"display,omitempty"`
	ID      string `json:"id"`
	Token   string `json:"token"`
	Secret  string `json:"secret"`
	Role    string `json:"role"`
}

// Keep the body compatible with relays that reject unknown JSON fields.
// A lock is metadata, not a replacement for a device or approval proof.
type devicePresence struct {
	Proofs     []deviceProof `json:"proofs"`
	state      string
	historyTag string
}

type deviceProof struct {
	ID       string `json:"id"`
	Token    string `json:"token"`
	Approval string `json:"approval"`
}

type deviceAccess struct {
	permission
	owner    *Account
	endpoint string
	devices  []deviceIdentity
}

func devicesKey(server string) string { return "devices-" + loginKey(server) }
func (a *Account) directory() (deviceAccess, error) {
	a.op.Lock()
	defer a.op.Unlock()
	return a.directoryLocked()
}
func (a *Account) directoryLocked() (deviceAccess, error) {
	a.mu.Lock()
	server := a.server
	a.mu.Unlock()
	permit, err := a.permit(server)
	if err != nil {
		return deviceAccess{}, err
	}
	access := deviceAccess{permission: permit, owner: a, endpoint: server}
	if a.store == nil {
		return access, noVault
	}
	raw := a.store.ReadLogin(devicesKey(server))
	if raw != "" && (json.Unmarshal([]byte(raw), &access.devices) != nil || len(access.devices) > 16) {
		return access, noVault
	}
	return access, nil
}

// Reconcile against the latest vault contents, not the snapshot sent to
// presence. A concurrent bind must survive an older response. Up to sixteen
// removals still take a single write to each vault item.
func (a *Account) saveDevices(d deviceAccess, add *deviceIdentity, remove ...deviceIdentity) error {
	a.op.Lock()
	defer a.op.Unlock()
	if d.ctx.Err() != nil || a.store == nil {
		return loginRequired
	}
	key := devicesKey(d.endpoint)
	var list []deviceIdentity
	if raw := a.store.ReadLogin(key); raw != "" && json.Unmarshal([]byte(raw), &list) != nil {
		return noVault
	}
	var removed []string
	if add != nil {
		for _, v := range list {
			if v.ID == add.ID {
				return noDevice
			}
		}
		list = append(list, *add)
	} else {
		// Match the original credentials too, in case the ID was rebound.
		list = slices.DeleteFunc(list, func(v deviceIdentity) bool {
			if !slices.Contains(remove, v) {
				return false
			}
			removed = append(removed, v.ID)
			return true
		})
		if len(removed) == 0 {
			return nil
		}
	}
	if len(list) > 16 {
		return errors.New("本机最多绑定 16 台设备，请先解除旧绑定")
	}
	raw, err := json.Marshal(list)
	if err != nil {
		return noVault
	}
	want := string(raw)
	if len(list) == 0 {
		want = ""
	}
	a.store.WriteLogin(key, want)
	if a.store.ReadLogin(key) != want {
		return noVault
	}
	if add != nil {
		// The initial binding is established only on an already live link.
		if d.token == "" {
			if book := a.bookLocked(d.endpoint); book != nil {
				_ = a.setNoteLocked(book, add.ID, deviceNote{LastConnected: time.Now().Unix()})
			}
		}
		return nil
	}
	book := a.bookLocked(d.endpoint)
	var notes map[string]deviceNote
	if book != nil {
		notes = maps.Clone(book.notes)
	}
	for _, id := range removed {
		delete(notes, id)
		a.clearApproval(id)
	}
	if book != nil && len(notes) != len(book.notes) {
		_ = a.saveBookLocked(book, notes)
	}
	return nil
}

func (d deviceAccess) lookup(id string) (deviceIdentity, error) {
	for _, v := range d.devices {
		if v.ID == id && isLoginToken(v.Token) && isLoginToken(v.Secret) {
			return v, nil
		}
	}
	return deviceIdentity{}, noDevice
}
func randomDeviceToken() string {
	var b [32]byte
	rand.Read(b[:])
	return encoding.EncodeToString(b[:])
}

// BindDevice is called only for an opt-in made before the attended connection.
// The directory gets a random role-specific proof, never the shared media key.
func (a *Account) BindDevice(l *Link, name string) error {
	return a.BindDisplay(l, name, "")
}

// A binding restricted to a virtual display retains that limit across
// verification as well as automatic reconnects. It stays in the local vault.
func (a *Account) BindDisplay(l *Link, name, display string) error {
	d, err := a.directory()
	if err != nil {
		return err
	}
	if l == nil || l.endpoint != d.endpoint || l.active.Load() == nil || len(d.devices) >= 16 {
		return noDevice
	}
	role := "viewer"
	if l.host {
		role = "host"
	}
	key, err := hkdf.Key(sha256.New, l.key[:], []byte(l.grant.Session), "spark-sharkode/binding/v1/"+l.grant.Device, 32)
	if err != nil {
		return err
	}
	entry := deviceIdentity{ID: l.grant.Device, Token: randomDeviceToken(), Secret: encoding.EncodeToString(key), Role: role, Display: display}
	var ack struct{ ID string }
	ctx, cancel := context.WithTimeout(l.ctx, 12*time.Second)
	defer cancel()
	stop := context.AfterFunc(d.ctx, cancel)
	defer stop()
	err = enroll(ctx, d.endpoint, "bind", l.grant.Token, d.token, map[string]string{"id": entry.ID, "role": role, "name": strings.TrimSpace(name), "token": entry.Token}, &ack)
	if err != nil {
		return err
	}
	if ack.ID != entry.ID {
		return invalidResponse
	}
	if err = a.saveDevices(d, &entry); err != nil {
		_ = enroll(d.ctx, d.endpoint, "unbind", entry.Token, d.token, map[string]string{"id": entry.ID}, nil)
		return err
	}
	return nil
}

// Only the validated, display-only part of a directory can be reused. The
// live rows (including rights and requests) always come from the current poll.
type savedRows struct {
	tag  string
	json string
}

// Both inputs are non-empty arrays encoded locally by json.Marshal.
func (h savedRows) appendTo(live []byte) string {
	if h.json == "" {
		return string(live)
	}
	return string(live[:len(live)-1]) + "," + h.json[1:]
}

// Devices validates each binding against local proof. Unpaired shares
// are temporary display rows; the relay verifies the selected account again on join.
func (a *Account) Devices() (string, error) {
	d, err := a.directory()
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	if d.ctx.Err() != nil {
		a.mu.Unlock()
		return "", loginRequired
	}
	if len(d.devices) == 0 && d.token == "" {
		if a.desktopState == devicepolicy.DesktopResumed {
			a.desktopState = ""
		}
		a.mu.Unlock()
		return "[]", nil
	}
	cycle := a.desktopCycle
	previous := a.history
	presence := devicePresence{state: a.desktopState, Proofs: make([]deviceProof, len(d.devices)), historyTag: previous.tag}
	for i, v := range d.devices {
		proof := deviceProof{ID: v.ID, Token: v.Token}
		if v.Role == "host" && presence.state != devicepolicy.DesktopLocked {
			proof.Approval = a.validApproval(v.ID).proof
		}
		presence.Proofs[i] = proof
	}
	a.mu.Unlock()
	type deviceRow struct {
		deviceNote
		BookKey       string              `json:"bookKey,omitempty"`
		CanImport     bool                `json:"canImport,omitempty"`
		AccountJoin   bool                `json:"accountJoin,omitempty"`
		NeedsPassword bool                `json:"needsPassword,omitempty"`
		OnlineSince   int64               `json:"onlineSince,omitempty"`
		Sharing       bool                `json:"sharing,omitempty"`
		Connected     bool                `json:"connected,omitempty"`
		Number        string              `json:"number,omitempty"`
		Rights        devicepolicy.Rights `json:"rights"`
		ID            string              `json:"id"`
		Role          string              `json:"role"`
		Host          string              `json:"host"`
		Viewer        string              `json:"viewer"`
		Request       string              `json:"request,omitempty"`
		Verified      bool                `json:"verified,omitempty"`
		CanReturn     bool                `json:"canReturn,omitempty"`
		NeedsCode     bool                `json:"needsCode,omitempty"`
		TrustedUntil  int64               `json:"trustedUntil,omitempty"`
		Renewable     bool                `json:"renewable,omitempty"`
		HostLocked    bool                `json:"hostLocked,omitempty"`
		HostOnline    bool                `json:"hostOnline"`
		ViewerOnline  bool                `json:"viewerOnline"`
	}
	var page devicebook.Presence[deviceRow]
	err = enroll(d.ctx, d.endpoint, "presence", "", d.token, presence, &page)
	if err != nil {
		return "", err
	}
	// A missing body (204) or null is not an authoritative empty list.
	// Never erase bindings on a malformed or interrupted response.
	if page.Rows == nil || (page.Tag != "" && (d.token == "" || !isLoginToken(page.Tag))) {
		return "", invalidResponse
	}
	var history savedRows
	if page.Tag != "" && len(page.Records) == 0 {
		if page.Tag != previous.tag || previous.json == "" {
			return "", invalidResponse
		}
		history = previous
	}
	if d.ctx.Err() != nil {
		return "", loginRequired
	}
	// History has no addresses, access rights or binding IDs. Its records
	// go through the same display-only validation as a legacy full list.
	rows := slices.Grow(page.Rows, len(page.Records))
	for _, item := range page.Records {
		role := "saved"
		if item.Self {
			role = "self"
		}
		rows = append(rows, deviceRow{Role: role, BookKey: item.BookKey, Host: item.Host, deviceNote: item.Note})
	}
	var notes map[string]deviceNote
	if len(d.devices) != 0 {
		a.op.Lock()
		if d.ctx.Err() == nil && a.store != nil {
			if book := a.bookLocked(d.endpoint); book != nil {
				notes = book.notes
			}
		}
		a.op.Unlock()
	}
	seen := map[string]bool{}
	for i, v := range rows {
		if v.BookKey != "" {
			if d.token == "" || !isLoginToken(v.BookKey) || !v.Normalize() || v.LastConnected < 0 {
				return "", invalidResponse
			}
		} else if d.token == "" {
			v.deviceNote = notes[v.ID]
		} else {
			v.deviceNote = deviceNote{}
		}
		if v.Role == "saved" || v.Role == "self" {
			// Account history is never a local credential. Construct a
			// display-only row rather than accepting any connection flags.
			if page.Tag != "" && i < len(page.Rows) {
				return "", invalidResponse
			}
			id := "note:" + v.BookKey
			if v.BookKey == "" || seen[id] || v.ID != "" || v.Host == "" || v.Number != "" {
				return "", invalidResponse
			}
			seen[id] = true
			rows[i] = deviceRow{ID: id, Role: v.Role, Host: v.Host, BookKey: v.BookKey, deviceNote: v.deviceNote}
			continue
		}
		if v.Role == "share" {
			// Not a binding. Never accept an ID, permissions, a pending request
			// or a reconnect grant for an account-discovered computer.
			id := "share:" + v.Number
			if d.token == "" || v.ID != "" || !paircode.Number(v.Number) || seen[id] || !v.Sharing {
				return "", invalidResponse
			}
			seen[id] = true
			rows[i] = deviceRow{ID: id, Role: "share", Host: v.Host, Number: v.Number, HostOnline: true, Sharing: true, AccountJoin: v.AccountJoin,
				BookKey: v.BookKey, deviceNote: v.deviceNote}
			continue
		}
		own, err := d.lookup(v.ID)
		if err != nil || v.Role != own.Role || seen[v.ID] {
			return "", invalidResponse
		}
		rows[i].deviceNote = v.deviceNote
		// Old vault items are scoped to the relay, not a DingTalk user.
		// Expose only the option to import, never another user's old labels.
		old := notes[v.ID]
		rows[i].CanImport = v.BookKey != "" && v.Labels == (devicebook.Labels{}) &&
			(old.Labels != (devicebook.Labels{}) || old.LastConnected > v.LastConnected)
		if v.Number != "" && !paircode.Number(v.Number) {
			return "", invalidResponse
		}
		seen[v.ID] = true
		// Old relays ignore the header. Never accept a queued request that
		// predates the unlock, even if a pre-lock poll completes late.
		if v.Role == "host" && v.Request != "" && presence.state != "" {
			_, err = a.AnswerDevice(v.ID, v.Request, false)
			if err != nil && !errors.Is(err, expired) {
				return "", err
			}
			rows[i].Request, rows[i].Verified = "", false
		}
	}
	if len(page.Records) > 0 {
		raw, err := json.Marshal(rows[len(page.Rows):])
		if err != nil {
			return "", err
		}
		history = savedRows{tag: page.Tag, json: string(raw)}
		rows = rows[:len(page.Rows)]
	}
	a.mu.Lock()
	if d.ctx.Err() == nil && a.history.tag == previous.tag {
		a.history = history
	}
	if cycle == a.desktopCycle && presence.state == devicepolicy.DesktopResumed && a.desktopState == presence.state {
		// The server only returns TrustedUntil for the matching host proof.
		// A cached device row or a poll from before the lock cannot resume it.
		for _, row := range rows {
			if row.Role == "host" && row.Connected && row.CanReturn && row.Rights.Allows("unattended") && row.TrustedUntil > time.Now().Unix() {
				if arm := a.validApproval(row.ID); arm.renewable {
					arm.confirmedCycle = cycle
					a.arms[row.ID] = arm
				}
			}
		}
		a.desktopState = ""
	}
	blocked := cycle != a.desktopCycle || a.desktopState != "" || presence.state == devicepolicy.DesktopLocked
	// Apply the same lock/approval snapshot to the whole list. Only a
	// host can have a local grant to compare against the relay's expiry.
	for i, v := range rows {
		rows[i].TrustedUntil, rows[i].Renewable = 0, false
		if v.Role != "host" {
			continue
		}
		if blocked {
			rows[i].Request, rows[i].Verified = "", false
		} else if v.TrustedUntil > time.Now().Unix() {
			if arm := a.validApproval(v.ID); arm.proof != "" {
				rows[i].TrustedUntil = min(v.TrustedUntil, arm.until.Unix())
				rows[i].Renewable = arm.renewable
			}
		}
		rows[i].CanReturn = rows[i].TrustedUntil > 0
	}
	a.mu.Unlock()
	var missing []deviceIdentity
	for _, v := range d.devices {
		if !seen[v.ID] {
			missing = append(missing, v)
		}
	}
	if len(missing) != 0 {
		if err = a.saveDevices(d, nil, missing...); err != nil {
			return "", err
		}
	}
	if d.ctx.Err() != nil {
		return "", loginRequired
	}
	if len(rows) == 0 {
		if history.json != "" {
			return history.json, nil
		}
		return "[]", nil
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return "", err
	}
	return history.appendTo(raw), nil
}
func (a *Account) ForgetDevice(id string) error {
	d, err := a.directory()
	if err != nil {
		return err
	}
	v, err := d.lookup(id)
	if err != nil {
		return err
	}
	a.clearApproval(id)
	err = enroll(d.ctx, d.endpoint, "unbind", v.Token, d.token, map[string]string{"id": id}, nil)
	if err != nil && !errors.Is(err, expired) {
		return err
	}
	return a.saveDevices(d, nil, v)
}

func (d deviceAccess) join(v deviceIdentity, g grant, request string, renewal *approvalRenewal) (*Link, error) {
	if !g.valid() || g.Rights == nil || !g.Rights.Enabled || g.Claim != "" || d.ctx.Err() != nil {
		return nil, invalidResponse
	}
	secret, err := encoding.DecodeString(v.Secret)
	if err != nil || len(secret) != 32 {
		return nil, noDevice
	}
	// The shared device secret is local-only. Fresh request and grant identities
	// isolate every approved connection, including after reconnects.
	key, err := hkdf.Key(sha256.New, secret, []byte(g.Session), "spark-sharkode/room/v1/"+g.Device+"/"+request, 32)
	if err != nil {
		return nil, err
	}
	g.binding = v.ID
	if v.Display != "" {
		g.display = v.Display
	}
	var joined func(time.Time)
	if d.token == "" {
		joined = func(at time.Time) { d.owner.rememberConnection(d.ctx, v.ID, at) }
	}
	return d.protect(startRole(d.endpoint, g, [32]byte(key), nil, v.Role == "host", renewal, joined)), nil
}

func (a *Account) AnswerDevice(id, request string, allow bool) (*Link, error) {
	if !allow {
		return a.answerDevice(id, request, "decline")
	}
	return a.answerDevice(id, request, "accept")
}

func (a *Account) OpenVerified(id, request string) (*Link, error) {
	return a.answerDevice(id, request, "verified")
}

func (a *Account) answerDevice(id, request, op string) (*Link, error) {
	d, err := a.directory()
	if err != nil {
		return nil, err
	}
	v, err := d.lookup(id)
	if err != nil || v.Role != "host" {
		return nil, noDevice
	}
	data := map[string]string{"id": id, "request": request}
	if op == "decline" {
		return nil, enroll(d.ctx, d.endpoint, op, v.Token, d.token, data, nil)
	}
	if !a.desktopReady() {
		return nil, noDevice
	}
	var g grant
	if err = enroll(d.ctx, d.endpoint, op, v.Token, d.token, data, &g); err != nil {
		return nil, err
	}
	if !a.desktopReady() {
		return nil, noDevice
	}
	return d.join(v, g, request, nil)
}

// DeviceCall allows a closed tab or cancelled request to terminate a long poll
// without leaving a late approval connected in the background.
type DeviceCall struct {
	code   string
	d      deviceAccess
	v      deviceIdentity
	ctx    context.Context
	cancel context.CancelFunc
	once   sync.Once
}

func (a *Account) RequestDevice(id string) (*DeviceCall, error) {
	d, err := a.directory()
	if err != nil {
		return nil, err
	}
	v, err := d.lookup(id)
	if err != nil || v.Role != "viewer" {
		return nil, noDevice
	}
	ctx, cancel := context.WithTimeout(d.ctx, 46*time.Second)
	return &DeviceCall{d: d, v: v, ctx: ctx, cancel: cancel}, nil
}
func (c *DeviceCall) Cancel() { c.cancel() }
func (c *DeviceCall) AwaitConnection() (*Link, error) {
	first := false
	c.once.Do(func() { first = true })
	if !first {
		return nil, noDevice
	}
	defer c.cancel()
	request, token := uuid.NewString(), randomDeviceToken()
	d, v := c.d, c.v
	data := map[string]string{"id": v.ID, "request": request, "token": token}
	// The relay can have committed the request (or a collected grant) while
	// the corresponding HTTP acknowledgement is lost to a close or timeout.
	// Always withdraw with the same one-time proof unless handing off a link.
	handedOff := false
	defer func() {
		if handedOff {
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(d.ctx), 2*time.Second)
		defer cancel()
		_ = enroll(ctx, d.endpoint, "cancel", v.Token, d.token, data, nil)
	}()
	if c.code != "" {
		data["code"] = c.code
		c.code = ""
	}
	err := enroll(c.ctx, d.endpoint, "request", v.Token, d.token, data, nil)
	delete(data, "code")
	if err != nil {
		return nil, err
	}
	var g grant
	for c.ctx.Err() == nil {
		err := enroll(c.ctx, d.endpoint, "collect", v.Token, d.token, data, &g)
		if err != nil {
			break
		}
		if g.Device != "" {
			if g.Token != token {
				return nil, invalidResponse
			}
			if c.ctx.Err() != nil {
				break
			}
			link, err := d.join(v, g, request, nil)
			if err == nil {
				if c.ctx.Err() != nil {
					link.Close()
					break
				}
				handedOff = true
			}
			return link, err
		}
	}
	return nil, errors.New("对方已拒绝、取消或请求已超时")
}
