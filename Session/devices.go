package session

import (
	"context"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"spark-sharkode/Session/devicepolicy"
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
	Proofs []map[string]string `json:"proofs"`
	state  string
}

type deviceAccess struct {
	permission
	endpoint string
	devices  []deviceIdentity
}

func devicesKey(server string) string { return "devices-" + loginKey(server) }
func (a *Account) directory() (deviceAccess, error) {
	a.op.Lock()
	defer a.op.Unlock()
	a.mu.Lock()
	server := a.server
	a.mu.Unlock()
	permit, err := a.permit(server)
	if err != nil {
		return deviceAccess{}, err
	}
	access := deviceAccess{permission: permit, endpoint: server}
	if a.store == nil {
		return access, noVault
	}
	raw := a.store.ReadLogin(devicesKey(server))
	if raw != "" && (json.Unmarshal([]byte(raw), &access.devices) != nil || len(access.devices) > 16) {
		return access, noVault
	}
	return access, nil
}
func (a *Account) saveDevice(d deviceAccess, entry deviceIdentity, remove bool) error {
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
	for i, v := range list {
		if v.ID == entry.ID {
			if remove {
				list = append(list[:i], list[i+1:]...)
			} else {
				return noDevice
			}
			break
		}
	}
	if !remove {
		list = append(list, entry)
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
	if err = a.saveDevice(d, entry, false); err != nil {
		_ = enroll(d.ctx, d.endpoint, "unbind", entry.Token, d.token, map[string]string{"id": entry.ID}, nil)
		return err
	}
	return nil
}

// Devices validates each binding against local proof. Unpaired shares
// are temporary display rows; the relay verifies the selected account again on join.
func (a *Account) Devices() (string, error) {
	d, err := a.directory()
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	if len(d.devices) == 0 && d.token == "" {
		if a.desktopState == devicepolicy.DesktopResumed {
			a.desktopState = ""
		}
		a.mu.Unlock()
		return "[]", nil
	}
	cycle := a.desktopCycle
	presence := devicePresence{state: a.desktopState}
	for _, v := range d.devices {
		proof := ""
		if presence.state != devicepolicy.DesktopLocked {
			proof = a.validApproval(v.ID).proof
		}
		presence.Proofs = append(presence.Proofs, map[string]string{"id": v.ID, "token": v.Token, "approval": proof})
	}
	a.mu.Unlock()
	type deviceRow struct {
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
	var rows []deviceRow
	err = enroll(d.ctx, d.endpoint, "presence", "", d.token, presence, &rows)
	if err != nil {
		return "", err
	}
	seen := map[string]bool{}
	for i, v := range rows {
		if v.Role == "share" {
			// Not a binding. Never accept an ID, permissions, a pending request
			// or a reconnect grant for an account-discovered computer.
			id := "share:" + v.Number
			if d.token == "" || v.ID != "" || !paircode.Number(v.Number) || seen[id] || !v.Sharing {
				return "", invalidResponse
			}
			seen[id] = true
			rows[i] = deviceRow{ID: id, Role: "share", Host: v.Host, Number: v.Number, HostOnline: true, Sharing: true, AccountJoin: v.AccountJoin}
			continue
		}
		own, err := d.lookup(v.ID)
		if err != nil || v.Role != own.Role || seen[v.ID] {
			return "", invalidResponse
		}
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
	a.mu.Lock()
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
	a.mu.Unlock()
	for i, v := range rows {
		if blocked && v.Role == "host" {
			rows[i].Request, rows[i].Verified = "", false
		}
		arm := a.approvalFor(v.ID)
		if v.Role != "host" || arm.proof == "" || v.TrustedUntil <= time.Now().Unix() {
			rows[i].TrustedUntil = 0
		} else {
			rows[i].TrustedUntil = min(v.TrustedUntil, arm.until.Unix())
			rows[i].Renewable = arm.renewable
		}
		if v.Role == "host" {
			rows[i].CanReturn = rows[i].TrustedUntil > 0
		}
	}
	for _, v := range d.devices {
		if !seen[v.ID] {
			if err = a.saveDevice(d, v, true); err != nil {
				return "", err
			}
		}
	}
	if len(rows) == 0 {
		return "[]", nil
	}
	raw, err := json.Marshal(rows)
	return string(raw), err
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
	return a.saveDevice(d, v, true)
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
	return d.protect(startRole(d.endpoint, g, [32]byte(key), nil, v.Role == "host", renewal)), nil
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
