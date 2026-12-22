package session

import (
	"context"
	"encoding/json"
	"errors"

	"spark-sharkode/internal/paircode"
)

// The OS vault contains only the displayed credentials for one installation
// and login. A new room always gets new keys, URL, and one-use claim.
type shareWindow struct {
	Owner, Number, Password string
	Until                   int64
}

func shareKey(server string) string { return "share-" + loginKey(server) }

func (a *Account) previousShare(server, owner string) shareWindow {
	a.op.Lock()
	defer a.op.Unlock()
	var old shareWindow
	if a.store != nil {
		raw := a.store.ReadLogin(shareKey(server))
		if json.Unmarshal([]byte(raw), &old) == nil && old.Owner == owner &&
			paircode.Number(old.Number) && paircode.Password(old.Password) &&
			old.Until > 0 {
			return old
		}
	}
	return shareWindow{}
}

func (a *Account) rememberShare(ctx context.Context, server string, current shareWindow) error {
	a.op.Lock()
	defer a.op.Unlock()
	if a.store == nil || ctx.Err() != nil {
		return loginExpired
	}
	key := shareKey(server)
	data, _ := json.Marshal(current)
	a.store.WriteLogin(key, string(data))
	if a.store.ReadLogin(key) != string(data) {
		a.store.WriteLogin(key, "")
		return errors.New("无法安全保存共享密码，请解锁系统凭据存储后重试")
	}
	return nil
}
