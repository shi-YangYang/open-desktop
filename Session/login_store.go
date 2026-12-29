package session

import (
	"context"
	"crypto/sha256"
	"errors"
	"time"
)

// LoginStore is implemented by the OS credential store, never the web panel.
// The key is scoped to an HTTPS origin. An empty value removes that login.
// Never prompt to unlock a vault. If unavailable, return empty without a plaintext fallback.
type LoginStore interface {
	ReadLogin(key string) string
	WriteLogin(key, value string)
}

// SetLoginStore installs the native adapter before the first connect.
func (a *Account) SetLoginStore(store LoginStore) {
	a.op.Lock()
	defer a.op.Unlock()
	a.store = store
	a.book = deviceBook{}
}

// Close stops this instance and its remote links. Unlike explicit logout,
// quitting must not revoke the user's still-valid application login.
func (a *Account) Close() {
	a.op.Lock()
	defer a.op.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reset("")
	a.store = nil
	a.book = deviceBook{}
}

func loginKey(origin string) string {
	key := sha256.Sum256([]byte(origin))
	return encoding.EncodeToString(key[:])
}

// A random, relay-scoped installation ID, independent of the share identity
// and of the renewable login. It never authenticates a device. Called under op.
func (a *Account) loginDevice(origin string) string {
	key := "install-" + loginKey(origin)
	if a.store != nil {
		if id := a.store.ReadLogin(key); isLoginToken(id) {
			return id
		}
	}
	if a.installSeed == "" {
		a.installSeed = randomDeviceToken()
	}
	id := loginKey(a.installSeed + ":" + origin)
	if a.store != nil {
		a.store.WriteLogin(key, id)
	}
	return id
}

func isLoginToken(token string) bool {
	if len(token) != 43 {
		return false
	}
	data, err := encoding.Strict().DecodeString(token)
	return err == nil && len(data) == 32
}

// Called under op, never under mu. Neither a saved token nor a local clock
// grants access: the original relay has to renew it before we can enter ready.
func (a *Account) restore(ctx context.Context, origin string) (string, time.Time, error) {
	if a.store == nil {
		return "", time.Time{}, nil
	}
	key := loginKey(origin)
	token := a.store.ReadLogin(key)
	if token == "" {
		return "", time.Time{}, nil
	}
	if isLoginToken(token) {
		sent := time.Now()
		reply, err := authCall(ctx, origin, "heartbeat", token, nil)
		if err == nil {
			deadline, e := reply.deadline(sent)
			if e == nil {
				return token, deadline, nil
			}
			err = e
		}
		if !errors.Is(err, loginExpired) {
			return "", time.Time{}, err
		}
	}
	a.store.WriteLogin(key, "")
	return "", time.Time{}, nil
}
