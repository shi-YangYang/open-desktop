package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// The app credentials stay on the relay. Neither the login policy file nor
// the admin API contains a DingTalk access token, AppKey or AppSecret.
type loginPolicy struct {
	Enabled bool   `json:"enabled"`
	CorpID  string `json:"corpId"`
}

type dingProvider struct {
	clientID, clientSecret, origin string
	client                         *http.Client
}

const callbackPath = "/v1/auth/dingtalk/callback"

func (d dingProvider) ready() bool {
	u, err := url.Parse(d.origin)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil &&
		d.origin == "https://"+u.Host && d.clientID != "" && d.clientSecret != ""
}

func (d dingProvider) authorize(corpID, state string) string {
	q := url.Values{
		"response_type": {"code"}, "client_id": {d.clientID}, "scope": {"openid corpid"},
		"corpId": {corpID}, "state": {state}, "prompt": {"consent"},
		"redirect_uri": {d.origin + callbackPath},
	}
	return "https://login.dingtalk.com/oauth2/auth?" + strings.ReplaceAll(q.Encode(), "+", "%20")
}

// Verify the organization returned by DingTalk itself, never a client field
// or the callback query. No third-party token is retained after sign-in.
func (d dingProvider) verify(ctx context.Context, code, corpID string) (time.Time, error) {
	denied := errors.New("钉钉授权未通过，请使用指定企业的账号重新登录")
	body, err := json.Marshal(map[string]string{
		"clientId": d.clientID, "clientSecret": d.clientSecret,
		"grantType": "authorization_code", "code": code,
	})
	if err != nil {
		return time.Time{}, denied
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.dingtalk.com/v1.0/oauth2/userAccessToken", bytes.NewReader(body))
	if err != nil {
		return time.Time{}, denied
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := d.client.Do(req)
	if err != nil {
		return time.Time{}, denied
	}
	defer res.Body.Close()
	var reply struct {
		CorpID      string `json:"corpId"`
		AccessToken string `json:"accessToken"`
		ExpireIn    int64  `json:"expireIn"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 32<<10)).Decode(&reply) != nil ||
		reply.CorpID != corpID || reply.AccessToken == "" || reply.ExpireIn <= 0 {
		return time.Time{}, denied
	}
	// Only the pending browser confirmation is bound to provider expiry.
	return time.Now().Add(time.Duration(min(reply.ExpireIn, int64(loginWindow/time.Second))) * time.Second), nil
}

var validCorpID = regexp.MustCompile(`^[a-zA-Z0-9_-]{4,128}$`)

func parsePolicy(raw []byte) (loginPolicy, error) {
	var input struct {
		Enabled *bool  `json:"enabled"`
		CorpID  string `json:"corpId"`
	}
	if json.Unmarshal(raw, &input) != nil || input.Enabled == nil {
		return loginPolicy{}, errors.New("请明确选择是否启用钉钉登录")
	}
	id := strings.TrimSpace(input.CorpID)
	if (*input.Enabled || id != "") && !validCorpID.MatchString(id) {
		return loginPolicy{}, errors.New("请填写正确的企业 ID（CorpId）")
	}
	return loginPolicy{*input.Enabled, id}, nil
}

func (g *gateway) loadLogin(dir string) error {
	a := &g.login
	a.path = filepath.Join(dir, "dingtalk-policy.json")
	a.provider = dingProvider{
		clientID:     strings.TrimSpace(os.Getenv("SPARK_SHARKODE_DINGTALK_CLIENT_ID")),
		clientSecret: strings.TrimSpace(os.Getenv("SPARK_SHARKODE_DINGTALK_CLIENT_SECRET")),
		origin:       strings.TrimSuffix(strings.TrimSpace(os.Getenv("SPARK_SHARKODE_PUBLIC_URL")), "/"),
		client:       &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
	raw, err := os.ReadFile(a.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	a.policy, err = parsePolicy(raw)
	return err
}

// Use a stable opaque tag for the policy only. Login activity must not
// invalidate a settings dialog while an administrator reviews a change.
func (p loginPolicy) tag() string {
	return fmt.Sprintf(`"%x"`, digest(fmt.Sprintf("%t:%s", p.Enabled, p.CorpID)))
}

var changedPolicy = errors.New("登录设置已被修改，请核对最新设置后再保存。")

func (g *gateway) loginOverview() map[string]any {
	g.mu.Lock()
	defer g.mu.Unlock()
	a := &g.login
	callback := ""
	if a.provider.ready() {
		callback = a.provider.origin + callbackPath
	}
	now := time.Now()
	valid, recent := 0, 0
	for _, l := range a.leases {
		if now.Before(l.expires) {
			valid++
			// Only confirmed logins and successful renewals move this deadline.
			if now.Sub(l.expires.Add(-leaseWindow)) <= 10*time.Minute {
				recent++
			}
		}
	}
	return map[string]any{
		"enabled": a.policy.Enabled, "corpId": a.policy.CorpID, "revision": a.policy.tag(),
		"configured": a.provider.ready(), "callback": callback,
		"online": valid, "recent": recent,
	}
}

func writePolicy(file string, policy loginPolicy) error { return saveJSON(file, policy) }

func saveJSON(file string, policy any) error {
	f, err := os.CreateTemp(filepath.Dir(file), ".pending-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(policy)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), file)
}

// Persist before publishing the new policy. Both host and viewer must obtain
// fresh grants when switching enterprises or changing the login requirement.
func (g *gateway) setLogin(policy loginPolicy, expected string) error {
	a := &g.login
	a.write.Lock()
	defer a.write.Unlock()
	g.mu.Lock()
	old := a.policy
	g.mu.Unlock()
	// Check inside the same write lock as persistence. Older clients
	// without If-Match retain the original request contract.
	if expected != "" && expected != old.tag() {
		return changedPolicy
	}
	if old == policy {
		return nil
	}
	if err := writePolicy(a.path, policy); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	a.policy = policy
	if !old.Enabled && !policy.Enabled {
		return nil
	}
	for _, lease := range a.leases {
		lease.timer.Stop()
	}
	clear(a.leases)
	clear(a.pending)
	for _, p := range g.devices {
		g.remove(p)
	}
	return nil
}

func (a *console) changeLogin(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
	if err != nil {
		fail(w, 400, "登录设置过长")
		return
	}
	policy, err := parsePolicy(body)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if policy.Enabled && !a.owner.login.provider.ready() {
		fail(w, 409, "请先在中转服务配置钉钉应用凭据和 HTTPS 访问地址")
		return
	}
	if err := a.owner.setLogin(policy, r.Header.Get("If-Match")); errors.Is(err, changedPolicy) {
		fail(w, http.StatusPreconditionFailed, err.Error())
		return
	} else if err != nil {
		fail(w, 500, "无法保存登录设置，原设置未改变")
		return
	}
	action := "dingtalk-off"
	if policy.Enabled {
		action = "dingtalk-on"
	}
	a.record(r, auditEvent{Action: action})
	w.WriteHeader(http.StatusNoContent)
}
