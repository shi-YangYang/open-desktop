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

	"spark-sharkode/Update"
	"spark-sharkode/internal/dinglogin"
)

// Only app settings submitted by an administrator are persisted. Environment
// defaults stay in the service environment. Never serialize the raw secret.
type loginPolicy struct {
	Enabled bool   `json:"enabled"`
	CorpID  string `json:"corpId"`
	app     dingApplication
}

type dingApplication struct {
	ClientID     string `json:"clientId,omitempty"`
	ClientSecret string `json:"clientSecret,omitempty"`
	PublicURL    string `json:"publicUrl,omitempty"`
}

type dingProvider struct {
	clientID, clientSecret, origin string
	client                         *http.Client
}

const callbackPath = "/v1/auth/dingtalk/callback"

func (d dingProvider) callbackURL() string {
	origin, err := update.Server(d.origin)
	if err != nil || origin != d.origin {
		return ""
	}
	return origin + callbackPath
}

func (d dingProvider) ready() bool {
	return d.callbackURL() != "" && d.clientID != "" && d.clientSecret != ""
}

func (d dingProvider) with(app dingApplication) dingProvider {
	if app.ClientID != "" {
		d.clientID = app.ClientID
	}
	if app.ClientSecret != "" {
		d.clientSecret = app.ClientSecret
	}
	if app.PublicURL != "" {
		d.origin = app.PublicURL
	}
	return d
}

func (d dingProvider) authorize(corpID, state string) string {
	q := url.Values{
		"response_type": {"code"}, "client_id": {d.clientID}, "scope": {"openid corpid"},
		"corpId": {corpID}, "state": {state}, "prompt": {"consent"},
		"redirect_uri": {d.origin + callbackPath},
	}
	return "https://login.dingtalk.com/oauth2/auth?" + strings.ReplaceAll(q.Encode(), "+", "%20")
}

var errWrongEnterprise = errors.New("企业不匹配，请使用管理员指定企业的钉钉账号登录。")

var errProfileUnavailable = errors.New(dinglogin.ProfileUnavailable)

type verifiedLogin struct {
	account         [32]byte
	authorizedUntil time.Time
}

// Verify the organization returned by DingTalk itself, never a client field
// or the callback query. No third-party token is retained after sign-in.
func (d dingProvider) verify(ctx context.Context, code, corpID string) (verifiedLogin, error) {
	denied := errors.New("钉钉授权未通过，请使用指定企业的账号重新登录")
	body, err := json.Marshal(map[string]string{
		"clientId": d.clientID, "clientSecret": d.clientSecret,
		"grantType": "authorization_code", "code": code,
	})
	if err != nil {
		return verifiedLogin{}, denied
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.dingtalk.com/v1.0/oauth2/userAccessToken", bytes.NewReader(body))
	if err != nil {
		return verifiedLogin{}, denied
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := d.client.Do(req)
	if err != nil {
		return verifiedLogin{}, denied
	}
	defer res.Body.Close()
	var reply struct {
		CorpID      string `json:"corpId"`
		AccessToken string `json:"accessToken"`
		ExpireIn    int64  `json:"expireIn"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 32<<10)).Decode(&reply) != nil ||
		reply.AccessToken == "" || reply.ExpireIn <= 0 {
		return verifiedLogin{}, denied
	}
	if corpID == "" || reply.CorpID == "" || reply.CorpID != corpID {
		return verifiedLogin{}, errWrongEnterprise
	}
	// The browser handoff is single-use, short-lived, and never outlives
	// either the provider token or the original pending login.
	until := time.Now().Add(time.Duration(min(reply.ExpireIn, 60)) * time.Second)
	// CorpID identifies a tenant, not a person. Use only the signed-in user's
	// provider identity, never a name or an ID supplied by the client.
	me, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.dingtalk.com/v1.0/contact/users/me", nil)
	if err != nil {
		return verifiedLogin{}, errProfileUnavailable
	}
	me.Header.Set("x-acs-dingtalk-access-token", reply.AccessToken)
	profile, err := d.client.Do(me)
	if err != nil {
		return verifiedLogin{}, errProfileUnavailable
	}
	defer profile.Body.Close()
	var user struct {
		UnionID string `json:"unionId"`
	}
	if profile.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(profile.Body, 32<<10)).Decode(&user) != nil ||
		strings.TrimSpace(user.UnionID) == "" {
		return verifiedLogin{}, errProfileUnavailable
	}
	return verifiedLogin{account: digest(corpID + "\x00" + user.UnionID), authorizedUntil: until}, nil
}

var validCorpID = regexp.MustCompile(`^[a-zA-Z0-9_-]{4,128}$`)

type loginFields struct {
	Enabled *bool  `json:"enabled"`
	CorpID  string `json:"corpId"`
}

func (f loginFields) policy() (loginPolicy, error) {
	if f.Enabled == nil {
		return loginPolicy{}, errors.New("请明确选择是否启用钉钉登录")
	}
	id := strings.TrimSpace(f.CorpID)
	if (*f.Enabled || id != "") && !validCorpID.MatchString(id) {
		return loginPolicy{}, errors.New("请填写正确的企业 ID（CorpId）")
	}
	return loginPolicy{Enabled: *f.Enabled, CorpID: id}, nil
}

var (
	validClientID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,256}$`)
	validSecret   = regexp.MustCompile(`^[!-~]{1,512}$`)
	missingApp    = errors.New("请填写 Client ID、Client Secret 和 HTTPS 访问地址")
	missingSecret = errors.New("更换 Client ID 时，请填写对应的 Client Secret")
)

func parsePolicy(raw []byte) (loginPolicy, error) {
	var input struct {
		loginFields
		dingApplication
	}
	if json.Unmarshal(raw, &input) != nil {
		return loginPolicy{}, errors.New("登录设置格式不正确")
	}
	p, err := input.policy()
	if err != nil {
		return loginPolicy{}, err
	}
	app := input.dingApplication
	app.ClientID = strings.TrimSpace(app.ClientID)
	app.ClientSecret = strings.TrimSpace(app.ClientSecret)
	if app.ClientID != "" && !validClientID.MatchString(app.ClientID) {
		return loginPolicy{}, errors.New("请填写正确的 Client ID")
	}
	if app.ClientSecret != "" && !validSecret.MatchString(app.ClientSecret) {
		return loginPolicy{}, errors.New("请填写正确的 Client Secret")
	}
	if app.PublicURL != "" {
		origin, e := update.Server(app.PublicURL)
		if e != nil || strings.ContainsAny(app.PublicURL, "?#") {
			return loginPolicy{}, errors.New("请输入 HTTPS 访问地址，不含路径、账号或参数")
		}
		app.PublicURL = origin
	}
	p.app = app
	return p, nil
}

func (g *gateway) loadLogin(dir string) error {
	a := &g.login
	a.path = filepath.Join(dir, "dingtalk-policy.json")
	a.revision = fmt.Sprintf(`"%s"`, secret())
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
	p, err := readLoginFile(a.path, raw)
	if err != nil {
		return err
	}
	a.policy = p
	a.provider = a.provider.with(p.app)
	return nil
}

// Device bindings follow the enterprise, not app credential rotations.
// The separate admin revision changes on every settings edit, never on heartbeat.
func (p loginPolicy) tag() string {
	return fmt.Sprintf(`"%x"`, digest(fmt.Sprintf("%t:%s", p.Enabled, p.CorpID)))
}

var changedPolicy = errors.New("登录设置已被修改，请核对最新设置后再保存。")

func (g *gateway) loginOverview() map[string]any {
	g.mu.Lock()
	defer g.mu.Unlock()
	a := &g.login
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
	callback := a.provider.callbackURL()
	return map[string]any{
		"enabled": a.policy.Enabled, "corpId": a.policy.CorpID, "revision": a.revision,
		"configured": a.provider.ready(), "callback": callback,
		"publicUrl": strings.TrimSuffix(callback, callbackPath), "clientId": a.provider.clientID,
		"hasClientSecret": a.provider.clientSecret != "",
		"online":          valid, "recent": recent,
	}
}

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
	old, provider, revision := a.policy, a.provider, a.revision
	g.mu.Unlock()
	// Check inside the same write lock as persistence. Older clients
	// without If-Match retain the original request contract.
	if expected != "" && expected != revision {
		return changedPolicy
	}
	// Omitted fields retain the configured application, including when login
	// is switched off. Never reuse one application's secret for a different ID.
	edit := policy.app
	if edit.ClientID != "" && edit.ClientID != provider.clientID && edit.ClientSecret == "" {
		return missingSecret
	}
	next := provider.with(edit)
	if (policy.Enabled || edit != (dingApplication{})) && !next.ready() {
		return missingApp
	}
	changed := old.Enabled != policy.Enabled || old.CorpID != policy.CorpID || next != provider
	if !changed && edit.ClientSecret == "" {
		return nil
	}
	// An explicit credential save should survive removal of the original
	// environment defaults, even if the operator re-entered the same values.
	policy.app = old.app
	if edit.ClientSecret != "" {
		policy.app.ClientID = next.clientID
		policy.app.ClientSecret = edit.ClientSecret
	}
	if edit.PublicURL != "" && (edit.ClientSecret != "" || edit.PublicURL != provider.origin) {
		policy.app.PublicURL = edit.PublicURL
	}
	if err := writePolicy(a.path, policy); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	a.policy, a.provider = policy, next
	g.activation = deviceCode{}
	a.revision = fmt.Sprintf(`"%s"`, secret())
	if !changed || !old.Enabled && !policy.Enabled {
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
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil {
		fail(w, 400, "登录设置过长")
		return
	}
	policy, err := parsePolicy(body)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if err := a.owner.setLogin(policy, r.Header.Get("If-Match")); errors.Is(err, changedPolicy) {
		fail(w, http.StatusPreconditionFailed, err.Error())
		return
	} else if errors.Is(err, missingApp) || errors.Is(err, missingSecret) {
		fail(w, http.StatusConflict, err.Error())
		return
	} else if err != nil {
		fail(w, 500, "无法保存登录设置，原设置未改变")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
