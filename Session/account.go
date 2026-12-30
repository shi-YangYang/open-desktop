package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"spark-sharkode/internal/dinglogin"
)

const (
	renewEvery     = 5 * time.Minute
	policyEvery    = 30 * time.Second
	maxLoginTTL    = 24 * time.Hour
	maxLoginWindow = 5 * time.Minute
	policyTTL      = 2 * time.Minute // guests must still recheck if enterprise login becomes required
)

// Account belongs to one running app. Display snapshots contain no provider,
// challenge or relay credentials. Only the native vault sees the login token.
type Account struct {
	op, mu                  sync.Mutex
	lifetime                context.Context // application lifetime, separate from each login
	installSeed             string          // fallback when the native store is unavailable; protected by op
	store                   LoginStore      // protected by op; credential I/O must not block status reads
	book                    deviceBook      // local display preferences, protected by op
	history                 savedRows       // immutable, login-scoped display records, protected by mu
	phase, server, reason   string
	proof, returnURL, token string
	android                 *dinglogin.AndroidLogin
	ctx                     context.Context
	cancel                  context.CancelFunc
	expires                 time.Time
	retrying                bool
	arms                    map[string]approval
	desktopState            string // protected by mu; never persisted
	desktopCycle            uint64
}

// Set by the client build scripts, not by the end user's environment.
var bundledRelay string

func BundledRelay() string { return bundledRelay }

func NewAccount() *Account {
	return &Account{phase: "server", server: bundledRelay, lifetime: context.Background()}
}

type loginReply struct {
	Android  *dinglogin.AndroidLogin `json:"android"`
	Enabled  *bool                   `json:"enabled"`
	URL      string                  `json:"url"`
	Proof    string                  `json:"proof"`
	ReturnTo string                  `json:"returnTo"`
	Token    string                  `json:"token"`
	TTL      int64                   `json:"ttlMs"`
}

func (reply loginReply) deadline(sent time.Time) (time.Time, error) {
	if reply.TTL <= 0 || reply.TTL > maxLoginTTL.Milliseconds() {
		return time.Time{}, invalidResponse
	}
	expiry := sent.Add(time.Duration(reply.TTL) * time.Millisecond)
	if !time.Now().Before(expiry) {
		return time.Time{}, loginExpired
	}
	return expiry, nil
}

var loginRequired = errors.New("请先完成钉钉登录")
var authorizationExpired = errors.New("登录已过期，请重新授权")
var loginExpired = errors.New("登录已失效，请重新连接")
var policyChanged = errors.New("钉钉登录配置已变更或不完整，请重新连接服务")
var busy = errors.New("登录请求较多，请稍后再试")
var unavailable = errors.New("无法验证中转服务，请检查 HTTPS 地址和网络")
var invalidResponse = errors.New("中转服务未返回有效的登录信息，请检查服务版本")

func authCall(ctx context.Context, server, path, token string, body any) (loginReply, error) {
	var result loginReply
	method := "POST"
	if path == "policy" {
		method = "GET"
	}
	var payload []byte
	if body != nil {
		payload, _ = json.Marshal(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, server+"/v1/auth/"+path, bytes.NewReader(payload))
	if err != nil {
		return result, unavailable
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if len(payload) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return result, unavailable
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 400:
		if start, ok := body.(dinglogin.Start); ok && start.Android {
			return result, sdkUnavailable
		}
	case 422:
		if path == "dingtalk/android" {
			return result, wrongEnterprise
		}
	case 204:
		if path == "logout" {
			return result, nil
		}
	case 401, 403, 410:
		if path == "dingtalk/android" && resp.StatusCode == 403 {
			return result, authorizationDenied
		}
		return result, loginExpired
	case 409:
		if path == "dingtalk/finish" || path == "dingtalk/android" {
			return result, errors.New(dinglogin.DeviceLimit)
		}
		return result, policyChanged
	case 424:
		if path == "dingtalk/android" {
			return result, errors.New(dinglogin.ProfileUnavailable)
		}
	case 429:
		return result, busy
	case 408, 500, 502, 503, 504:
		return result, unavailable
	case 200:
		// A successful HTTP status alone is not a renewal. If the transport
		// fails mid-body, keep the old deadline and retry. A complete but
		// invalid reply is a protocol error, not a temporary outage.
		const maxReply = 8192
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
		if readErr != nil {
			return result, unavailable
		}
		if len(data) <= maxReply && json.Unmarshal(data, &result) == nil {
			return result, nil
		}
	}
	return result, invalidResponse
}

// Only the relay origin is extracted from an invitation. Its fragment, claim
// and media key are never sent to the policy endpoint or saved as preferences.
func loginServer(input string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(input))
	if err != nil || !address(u) || !(u.Scheme == scheme || u.Scheme == "https" && u.RawQuery == "" && u.Fragment == "") {
		return "", errors.New("请输入 HTTPS 中转地址或完整配对链接")
	}
	return "https://" + u.Host, nil
}

func (a *Account) reset(reason string) {
	a.arms = nil
	a.history = savedRows{}
	a.desktopCycle++
	a.desktopState = ""
	if a.cancel != nil {
		a.cancel()
	}
	a.phase, a.reason = "server", reason
	a.proof, a.returnURL, a.token = "", "", ""
	a.android = nil
	a.cancel, a.ctx = nil, nil
	a.expires = time.Time{}
	a.retrying = false
}

func (a *Account) expireAccess() {
	reason := loginExpired
	if a.token == "" {
		reason = unavailable
	}
	a.reset(reason.Error())
}

func (a *Account) checkExpiry() {
	if time.Now().Before(a.expires) {
		return
	}
	switch a.phase {
	case "ready":
		a.expireAccess()
	case "authorizing":
		a.reset(authorizationExpired.Error())
		a.phase = "login"
	}
}

func (a *Account) snapshot(browser string, preferApp bool, err error) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.checkExpiry()
	message := a.reason
	if err != nil {
		message = err.Error()
	}
	var expiresAt int64
	if a.token != "" {
		expiresAt = a.expires.Unix()
	}
	if a.phase != "authorizing" {
		browser = ""
	}
	// Both launch URLs are one-shot native output. The proof stays in Account.
	var app string
	if preferApp && browser != "" && !androidApp {
		app = "dingtalk://dingtalkclient/page/link?url=" + url.QueryEscape(browser)
		if !nativeMobile {
			app += "&pc_slide=true"
		}
	}
	view := map[string]any{
		"phase": a.phase, "server": a.server, "authenticated": a.token != "",
		"url": browser, "dingTalkURL": app, "error": message, "retrying": a.retrying, "expiresAt": expiresAt,
	}
	if preferApp && a.android != nil {
		view["android"] = a.android
	}
	b, _ := json.Marshal(view)
	return string(b)
}

// Native mobile apps deliver the browser return directly, never through JS.
func (a *Account) Action(op, input string) string {
	if op == "status" {
		return a.snapshot("", false, nil)
	}
	a.op.Lock()
	defer a.op.Unlock()
	browser, err := a.perform(op, strings.TrimSpace(input))
	return a.snapshot(browser, op == "login", err)
}

func (a *Account) connect(ctx context.Context, input string, resume bool) error {
	if input == "" {
		input = bundledRelay
	}
	origin, err := loginServer(input)
	if err != nil {
		return err
	}
	if bundledRelay != "" && origin != bundledRelay {
		return errors.New("此客户端只能连接内置中转服务")
	}
	response, err := authCall(ctx, origin, "policy", "", nil)
	if err != nil {
		return err
	}
	if response.Enabled == nil {
		return invalidResponse
	}
	var token string
	var expiry time.Time
	if *response.Enabled && resume {
		token, expiry, err = a.restore(ctx, origin)
		if err != nil {
			return err
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.server, a.reason = origin, ""
	switch {
	case !*response.Enabled:
		a.enter("", time.Now().Add(policyTTL))
	case token != "":
		a.enter(token, expiry)
	default:
		a.phase = "login"
	}
	return nil
}

func (a *Account) perform(op, input string) (string, error) {
	a.mu.Lock()
	phase, server, proof, token := a.phase, a.server, a.proof, a.token
	if op == "logout" || ((op == "cancel" || op == "browser") && phase == "authorizing") {
		a.reset("")
		if op != "logout" {
			a.phase = "login"
		} else {
			a.server = bundledRelay
		}
		a.mu.Unlock()
		if op == "logout" && server != "" && a.store != nil {
			a.store.WriteLogin(loginKey(server), "")
			a.store.WriteLogin(shareKey(server), "")
		}
		if token == "" {
			token = proof
		}
		if token != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, _ = authCall(ctx, server, "logout", token, nil)
		}
		if op == "browser" {
			// DingTalk may have consumed the first URL. Revoke that attempt and
			// bind a fresh one to the browser instead of reusing a stale state.
			return a.startLogin(server, false)
		}
		if op == "logout" && phase == "ready" && bundledRelay != "" {
			return "", a.connect(a.lifetime, bundledRelay, false)
		}
		return "", nil
	}
	a.mu.Unlock()
	ctx := a.lifetime
	switch {
	case op == "connect" && phase == "server":
		return "", a.connect(ctx, input, true)
	case op == "login" && phase == "login":
		return a.startLogin(server, androidApp)
	case op == "browser" && androidApp && phase == "login":
		return a.startLogin(server, false)
	case op == "androidReturn" && androidApp && phase == "authorizing":
		return "", a.finishAndroid(input)
	case op == "return" && nativeMobile && phase == "authorizing":
		return "", a.finishLogin(input)
	default:
		return "", errors.New("登录状态已变化，请重新操作")
	}
}

func (a *Account) enter(token string, deadline time.Time) {
	if a.cancel != nil {
		a.cancel()
	}
	a.phase, a.token, a.proof, a.returnURL, a.reason = "ready", token, "", "", ""
	a.history = savedRows{}
	a.android = nil
	a.ctx, a.cancel = context.WithCancel(a.lifetime)
	a.expires = deadline
	a.retrying = false
	go a.watch(a.ctx, a.server, token, deadline, renewEvery)
}

// Guests poll policy separately: their 2-minute access window is not a
// DingTalk login. Keep older relays with short login leases usable too.
func renewDelay(token string, lifetime, interval time.Duration) time.Duration {
	if token == "" || lifetime < 2*interval {
		return min(interval, policyEvery, max(time.Second, lifetime/2))
	}
	return interval
}

// A temporary outage cannot extend a login. Retry while the last confirmed
// lease is valid, without bunching up heartbeats after sleep or a slow reply.
func (a *Account) watch(ctx context.Context, server, token string, deadline time.Time, interval time.Duration) {
	start := time.Now()
	period := renewDelay(token, deadline.Sub(start), interval)
	next := start.Add(period)
	var retry time.Duration
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(min(time.Until(next), time.Until(deadline))):
		}
		sent := time.Now()
		if !sent.Before(deadline) {
			break
		}
		call, cancel := context.WithDeadline(ctx, deadline)
		op := "heartbeat"
		if token == "" {
			op = "policy"
		}
		result, err := authCall(call, server, op, token, nil)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, unavailable) || errors.Is(err, busy) {
			a.mu.Lock()
			if ctx != a.ctx {
				a.mu.Unlock()
				return
			}
			a.retrying = true
			a.mu.Unlock()
			retry = min(period, max(15*time.Second, retry*2))
			next = time.Now().Add(retry)
			continue
		}
		if err != nil {
			break
		}
		if token == "" {
			if result.Enabled == nil {
				break
			}
			if *result.Enabled {
				a.mu.Lock()
				if ctx == a.ctx {
					a.reset("")
					a.phase = "login"
				}
				a.mu.Unlock()
				return
			}
			deadline = sent.Add(policyTTL)
		} else {
			deadline, err = result.deadline(sent)
			if err != nil {
				break
			}
		}
		a.mu.Lock()
		if ctx != a.ctx {
			a.mu.Unlock()
			return
		}
		a.expires = deadline
		a.retrying = false
		a.mu.Unlock()
		retry = 0
		period = renewDelay(token, deadline.Sub(sent), interval)
		next = sent.Add(period)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if ctx == a.ctx {
		a.expireAccess()
	}
}

type permission struct {
	ctx   context.Context
	token string
}

func (a *Account) permit(endpoint string) (permission, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.checkExpiry()
	if a.phase != "ready" {
		return permission{}, loginRequired
	}
	if endpoint != a.server {
		if bundledRelay != "" {
			return permission{}, errors.New("配对链接不属于此客户端的中转服务")
		}
		return permission{}, errors.New("配对链接来自另一台中转服务器，请先在设置中切换服务器")
	}
	return permission{a.ctx, a.token}, nil
}

func (p permission) protect(link *Link) *Link {
	if p.ctx.Done() != nil {
		stop := context.AfterFunc(p.ctx, link.Close)
		context.AfterFunc(link.ctx, func() { stop() })
	}
	return link
}
