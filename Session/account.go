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
)

const (
	renewEvery      = 5 * time.Minute
	policyEvery     = 30 * time.Second
	maxLoginTTL     = 24 * time.Hour
	maxConfirmation = 5 * time.Minute
	policyTTL       = 2 * time.Minute // guests must still recheck if enterprise login becomes required
)

// Account belongs to one running app. Display snapshots contain no provider,
// challenge or relay credentials. Only the native vault sees the login token.
type Account struct {
	op, mu                sync.Mutex
	store                 LoginStore // protected by op; credential I/O must not block status reads
	phase, server, reason string
	proof, token          string
	ctx                   context.Context
	cancel                context.CancelFunc
	expires               time.Time
	retrying              bool
	arms                  map[string]approval
}

// Set by the client build scripts, not by the end user's environment.
var bundledRelay string

func BundledRelay() string { return bundledRelay }

func NewAccount() *Account { return &Account{phase: "server", server: bundledRelay} }

type loginReply struct {
	Enabled *bool  `json:"enabled"`
	URL     string `json:"url"`
	Proof   string `json:"proof"`
	Token   string `json:"token"`
	TTL     int64  `json:"ttlMs"`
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
var confirmationExpired = errors.New("本次确认已失效，请重新授权")
var loginExpired = errors.New("登录已失效，请重新连接")
var policyChanged = errors.New("钉钉登录配置已变更或不完整，请重新连接服务")
var busy = errors.New("登录请求较多，请稍后再试")
var unavailable = errors.New("无法验证中转服务，请检查 HTTPS 地址和网络")
var invalidResponse = errors.New("中转服务未返回有效的登录信息，请检查服务版本")

func authCall(ctx context.Context, server, path, token, pin string) (loginReply, error) {
	var result loginReply
	method := "POST"
	if path == "policy" {
		method = "GET"
	}
	var payload []byte
	if pin != "" {
		payload, _ = json.Marshal(map[string]string{"pin": pin})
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
	case 204:
		if path == "logout" {
			return result, nil
		}
	case 401, 403, 410:
		return result, loginExpired
	case 400:
		if path == "dingtalk/finish" {
			return result, errors.New("请先在浏览器完成授权，再核对 8 位确认码")
		}
	case 409:
		return result, policyChanged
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
	if a.cancel != nil {
		a.cancel()
	}
	a.phase, a.reason = "server", reason
	a.proof, a.token = "", ""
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
	case "confirm":
		a.reset(confirmationExpired.Error())
		a.phase = "login"
	}
}

func (a *Account) snapshot(browser string, err error) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.checkExpiry()
	message := a.reason
	if err != nil {
		message = err.Error()
	}
	var expiresAt, confirmExpiresAt int64
	if a.token != "" {
		expiresAt = a.expires.Unix()
	} else if a.phase == "confirm" {
		confirmExpiresAt = a.expires.Unix()
	} else {
		browser = ""
	}
	b, _ := json.Marshal(map[string]any{
		"phase": a.phase, "server": a.server, "authenticated": a.token != "",
		"url": browser, "error": message, "retrying": a.retrying, "expiresAt": expiresAt,
		"confirmExpiresAt": confirmExpiresAt,
	})
	return string(b)
}

// Action is also used by gomobile. The only client input to the login exchange
// is the one-use browser confirmation, not a user ID or a claimed CorpId.
func (a *Account) Action(op, input string) string {
	if op == "status" {
		return a.snapshot("", nil)
	}
	a.op.Lock()
	defer a.op.Unlock()
	browser, err := a.perform(op, strings.TrimSpace(input))
	return a.snapshot(browser, err)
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
	response, err := authCall(ctx, origin, "policy", "", "")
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
	if op == "confirm" && a.phase == "confirm" {
		a.checkExpiry()
		if a.phase != "confirm" {
			a.mu.Unlock()
			return "", confirmationExpired
		}
	}
	phase, server, proof, token := a.phase, a.server, a.proof, a.token
	if op == "logout" || (op == "cancel" && phase == "confirm") {
		a.reset("")
		if op == "cancel" {
			a.phase = "login"
		} else {
			a.server = bundledRelay
		}
		a.mu.Unlock()
		if op == "logout" && server != "" && a.store != nil {
			a.store.WriteLogin(loginKey(server), "")
		}
		if token == "" {
			token = proof
		}
		if token != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, _ = authCall(ctx, server, "logout", token, "")
		}
		if op == "logout" && phase == "ready" && bundledRelay != "" {
			return "", a.connect(context.Background(), bundledRelay, false)
		}
		return "", nil
	}
	a.mu.Unlock()
	ctx := context.Background()
	switch {
	case op == "connect" && phase == "server":
		return "", a.connect(ctx, input, true)
	case op == "login" && phase == "login":
		sent := time.Now()
		result, err := authCall(ctx, server, "dingtalk/start", "", "")
		if errors.Is(err, policyChanged) {
			// A managed build has no server switch. Let the reconnect button
			// fetch policy again rather than leaving this screen stuck on 409.
			a.mu.Lock()
			a.reset(err.Error())
			a.mu.Unlock()
		}
		if err != nil {
			return "", err
		}
		dest, err := url.Parse(result.URL)
		if err != nil || dest.User != nil || dest.Scheme != "https" || "https://"+dest.Host != server ||
			dest.Path != "/v1/auth/dingtalk/authorize" || dest.Fragment != "" || len(dest.Query().Get("request")) != 43 || len(result.Proof) != 43 {
			return "", errors.New("授权地址与中转服务不一致，请检查 HTTPS 访问地址")
		}
		// Older relays did not report a TTL. The confirmation window starts
		// with this request, never when the user comes back from the browser.
		if result.TTL == 0 {
			result.TTL = maxConfirmation.Milliseconds()
		}
		if result.TTL < 0 || result.TTL > maxConfirmation.Milliseconds() {
			return "", invalidResponse
		}
		deadline := sent.Add(time.Duration(result.TTL) * time.Millisecond)
		if !time.Now().Before(deadline) {
			return "", confirmationExpired
		}
		a.mu.Lock()
		a.proof, a.phase, a.reason, a.expires = result.Proof, "confirm", "", deadline
		a.mu.Unlock()
		return result.URL, nil
	case op == "confirm" && phase == "confirm":
		if len(input) != 8 || strings.Trim(input, "0123456789") != "" {
			return "", errors.New("请输入浏览器显示的 8 位数字")
		}
		sent := time.Now()
		result, err := authCall(ctx, server, "dingtalk/finish", proof, input)
		if err != nil {
			if errors.Is(err, loginExpired) {
				a.mu.Lock()
				a.reset(confirmationExpired.Error())
				a.phase = "login"
				a.mu.Unlock()
				return "", confirmationExpired
			}
			return "", err
		}
		deadline, err := result.deadline(sent)
		if err != nil || !isLoginToken(result.Token) {
			return "", invalidResponse
		}
		if a.store != nil {
			a.store.WriteLogin(loginKey(server), result.Token)
		}
		a.mu.Lock()
		a.enter(result.Token, deadline)
		a.mu.Unlock()
		return "", nil
	default:
		return "", errors.New("登录状态已变化，请重新操作")
	}
}

func (a *Account) enter(token string, deadline time.Time) {
	a.phase, a.token, a.proof, a.reason = "ready", token, "", ""
	a.ctx, a.cancel = context.WithCancel(context.Background())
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
		result, err := authCall(call, server, op, token, "")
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
