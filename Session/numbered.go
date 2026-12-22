package session

import (
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"net/url"
	"strings"
	"time"

	"spark-sharkode/internal/paircode"
)

var (
	ErrActivationRequired = errors.New("请在管理后台的设备权限中生成本机激活码")
	ErrOwnerSetup         = errors.New("请让管理员首次激活本机")
	invalidPassword       = errors.New("请输入 4～8 位数字连接密码")
)

// A random installation credential, not a hardware ID or a shared relay key.
// The server assigns the public number; the local credential never goes to JS.
func (a *Account) hostIdentity(endpoint string) (string, error) {
	a.op.Lock()
	defer a.op.Unlock()
	if a.store == nil {
		return "", noHostVault
	}
	key := "host-" + loginKey(endpoint)
	id := a.store.ReadLogin(key)
	if id == "" {
		id = randomDeviceToken()
		a.store.WriteLogin(key, id)
		if a.store.ReadLogin(key) != id {
			return "", noHostVault
		}
	}
	if !isLoginToken(id) {
		return "", noHostVault
	}
	return id, nil
}

var noHostVault = errors.New("无法保存本机身份，请解锁系统凭据存储后重试")

// OpenShare runs only while this computer is explicitly sharing. Both a
// restart and a new viewer require an independent room and a valid login.
func (a *Account) OpenShare(server, password, activation string) (*Link, error) {
	return a.OpenNamedShare(server, password, activation, "")
}

// OpenNamedShare advertises a display name, independently of allowing future
// connections. A name never activates a binding or grants access.
func (a *Account) OpenNamedShare(server, password, activation, name string) (*Link, error) {
	access, err := a.permit(server)
	if err != nil {
		return nil, err
	}
	if password != "" && !paircode.Password(password) {
		return nil, invalidPassword
	}
	if access.token != "" {
		activation = ""
	}
	id, err := a.hostIdentity(server)
	if err != nil {
		return nil, err
	}
	private, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	var reply struct {
		grant
		Password string
		TTL      int64 `json:"ttlMs,string"`
	}
	data := map[string]string{"identity": id, "password": password, "public": encoding.EncodeToString(private.PublicKey().Bytes())}
	owner := loginKey(id + ":" + access.token)
	previous := a.previousShare(server, owner)
	if previous.Number != "" && (password == "" || password == previous.Password) {
		if time.Now().UnixMilli() < previous.Until {
			data["previous"], data["password"] = previous.Number, previous.Password
		} else {
			// Never send an expired password back, even if the user retyped
			// it. Generate a different one before the room becomes visible.
			password, err = paircode.Fresh(previous.Password)
			if err != nil {
				return nil, err
			}
			data["password"] = password
		}
	}
	sent := time.Now()
	if err = enroll(access.ctx, server, "share", activation, access.token, data, &reply); err != nil {
		return nil, err
	}
	u, err := url.Parse(server)
	if err != nil || !paircode.Number(reply.Number) || !paircode.Password(reply.Password) ||
		(reply.Password != password && password != "" && (data["previous"] == "" || reply.Number == previous.Number)) ||
		reply.TTL <= 0 || reply.TTL > paircode.Window.Milliseconds() {
		return nil, invalidResponse
	}
	duration := time.Duration(reply.TTL) * time.Millisecond
	deadline := sent.Add(duration)
	current := shareWindow{Owner: owner, Number: reply.Number, Password: reply.Password, Until: deadline.UnixMilli()}
	offer := &invitation{private: private, password: reply.Password, deadline: deadline, refreshAfter: time.Now().Add(duration)}
	if access.token != "" {
		offer.name = strings.TrimSpace(name)
	}
	offer.remember = func(password string) error {
		next := current
		next.Password = password
		return a.rememberShare(access.ctx, server, next)
	}
	link, err := startInvitation(access, server, u.Host, reply.grant, offer)
	if err != nil {
		return nil, err
	}
	if err := offer.remember(reply.Password); err != nil {
		link.Close()
		return nil, err
	}
	return link, nil
}

func (l *Link) DeviceNumber() string { return l.grant.Number }
func (l *Link) PairingID() string    { return l.grant.Device }

func (l *Link) ConnectionPassword() string {
	if offer := l.invite.Load(); offer != nil && l.ctx.Err() == nil && time.Now().Before(offer.deadline) {
		return offer.password
	}
	return ""
}

// Changing the password cannot restart the clock or resurrect a claimed link.
func (l *Link) ChangePassword(password string) error {
	if password != "" && !paircode.Password(password) {
		return invalidPassword
	}
	l.passwordMu.Lock()
	defer l.passwordMu.Unlock()
	old := l.invite.Load()
	if old == nil || old.private == nil || l.ConnectionPassword() == "" {
		return expired
	}
	var result struct{ Password string }
	if err := l.post(l.ctx, "share-password", map[string]string{"device": l.grant.Device, "password": password}, &result); err != nil {
		return err
	}
	if !paircode.Password(result.Password) || (password != "" && password != result.Password) {
		return invalidResponse
	}
	if old.remember != nil {
		if err := old.remember(result.Password); err != nil {
			l.Close()
			return err
		}
	}
	next := *old
	next.password = result.Password
	if !l.invite.CompareAndSwap(old, &next) {
		return expired
	}
	return nil
}

// Account authorization or a PIN authorizes one claim over HTTPS. Media still uses a fresh
// per-session key, never the PIN, the installation credential or a relay token.
// Both sides bind the same ordered public keys and room to the wire handshake.
func numberKey(private *ecdh.PrivateKey, public string, g grant, host bool) ([32]byte, error) {
	raw, err := encoding.Strict().DecodeString(public)
	if err != nil || !paircode.Number(g.Number) {
		return [32]byte{}, badPacket
	}
	peer, err := ecdh.X25519().NewPublicKey(raw)
	if err != nil {
		return [32]byte{}, badPacket
	}
	shared, err := private.ECDH(peer)
	if err != nil {
		return [32]byte{}, badPacket
	}
	first, second := encoding.EncodeToString(private.PublicKey().Bytes()), public
	if !host {
		first, second = second, first
	}
	info := "open-desktop/number/v1/" + g.Number + "/" + g.Device + "/" + first + "/" + second
	key, err := hkdf.Key(sha256.New, shared, []byte(g.Session), info, 32)
	if err != nil {
		return [32]byte{}, badPacket
	}
	return [32]byte(key), nil
}

// OpenNumber never takes a URL from the caller. Use only the selected account
// origin, with the same login expiry and cancellation as an invitation.
func (a *Account) OpenNumber(number, password string) (*Link, error) {
	number = strings.ReplaceAll(strings.TrimSpace(number), " ", "")
	if !paircode.Number(number) {
		return nil, errors.New("请输入 9 位设备代码")
	}
	if password != "" && !paircode.Password(password) {
		return nil, invalidPassword
	}
	a.mu.Lock()
	endpoint := a.server
	a.mu.Unlock()
	access, err := a.permit(endpoint)
	if err != nil {
		return nil, err
	}
	op := "join"
	if password == "" {
		if access.token == "" {
			return nil, invalidPassword
		}
		op = "join-account"
	}
	private, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	data := map[string]string{"number": number, "public": encoding.EncodeToString(private.PublicKey().Bytes())}
	if password != "" {
		data["password"] = password
	}
	var reply struct {
		grant
		Public string
	}
	if err = enroll(access.ctx, endpoint, op, "", access.token, data, &reply); err != nil {
		return nil, err
	}
	if !reply.valid() || reply.Number != number || reply.Claim != "" {
		return nil, invalidResponse
	}
	key, err := numberKey(private, reply.Public, reply.grant, false)
	if err != nil {
		return nil, err
	}
	return access.protect(start(endpoint, reply.grant, key, "")), nil
}
