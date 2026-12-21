package main

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"html/template"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	loginWindow   = 5 * time.Minute
	leaseWindow   = 24 * time.Hour
	browserCookie = "__Host-spark-ding"
)

type logins struct {
	// Session and policy state share gateway.mu with enrolment. write also
	// serializes file replacement without blocking the relay on disk I/O.
	write    sync.Mutex
	path     string
	revision string
	provider dingProvider
	policy   loginPolicy
	pending  map[[32]byte]*signIn
	leases   map[[32]byte]*lease
}

type signIn struct {
	launch, browser, state, pin [32]byte
	deadline, authorizedUntil   time.Time
	attempts                    int
}

type lease struct {
	expires time.Time
	timer   *time.Timer
}

func (g *gateway) loginRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/auth/policy", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		enabled := g.login.policy.Enabled
		g.mu.Unlock()
		respond(w, map[string]bool{"enabled": enabled})
	})
	mux.HandleFunc("POST /v1/auth/dingtalk/start", g.startLogin)
	mux.HandleFunc("GET /v1/auth/dingtalk/authorize", g.browserLogin)
	mux.HandleFunc("GET "+callbackPath, g.callback)
	mux.HandleFunc("POST /v1/auth/dingtalk/finish", g.finishLogin)
	mux.HandleFunc("POST /v1/auth/heartbeat", g.heartbeat)
	mux.HandleFunc("POST /v1/auth/logout", g.logoutClient)
}

func (g *gateway) startLogin(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	a := &g.login
	if !a.policy.Enabled || !a.provider.ready() {
		g.mu.Unlock()
		fail(w, 409, "钉钉登录未开启或服务端配置不完整")
		return
	}
	now := time.Now()
	for id, item := range a.pending {
		if !now.Before(item.deadline) {
			delete(a.pending, id)
		}
	}
	if len(a.pending) >= 256 || len(a.leases) >= 512 {
		g.mu.Unlock()
		fail(w, 429, "登录请求较多，请稍后再试")
		return
	}
	launch, proof := secret(), secret()
	origin := a.provider.origin
	a.pending[digest(proof)] = &signIn{launch: digest(launch), deadline: now.Add(loginWindow)}
	g.mu.Unlock()
	// The proof stays in the native app. A forwarded browser URL alone cannot
	// sign in a different computer: the browser displays a one-use confirmation.
	respond(w, map[string]any{
		"url":   origin + "/v1/auth/dingtalk/authorize?request=" + launch,
		"proof": proof, "ttlMs": loginWindow.Milliseconds(),
	})
}

func loginCookie(value string, age int) *http.Cookie {
	return &http.Cookie{Name: browserCookie, Value: value, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, Path: "/", MaxAge: age}
}

func (g *gateway) browserLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	id := r.URL.Query().Get("request")
	g.mu.Lock()
	for _, item := range g.login.pending {
		if matches(item.launch, id) && time.Now().Before(item.deadline) {
			browser, state := secret(), secret()
			item.launch = [32]byte{}
			item.browser, item.state = digest(browser), digest(state)
			location := g.login.provider.authorize(g.login.policy.CorpID, state)
			g.mu.Unlock()
			http.SetCookie(w, loginCookie(browser, int(loginWindow.Seconds())))
			http.Redirect(w, r, location, http.StatusFound)
			return
		}
	}
	g.mu.Unlock()
	http.Error(w, "登录链接已失效，请返回客户端重试。", 410)
}

var successPage = template.Must(template.New("complete").Parse(`<!doctype html>
<html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>钉钉验证 · Open Desktop</title>
<style>body{font:16px/1.6 system-ui;margin:0;background:#f4f7fc;color:#192742}main{margin:12vh auto;padding:28px;max-width:360px}h1{font-size:23px}b{display:block;background:white;border:1px solid #d8e1f4;border-radius:16px;padding:18px;text-align:center;letter-spacing:.13em;font-size:32px;color:#1664ed;user-select:all}</style>
<main>Open Desktop<h1>钉钉身份已确认</h1><b>{{.}}</b><p>请在发起登录后 5 分钟内，回到原客户端输入确认码。请勿转发。</p></main></html>`))

func (g *gateway) callback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	q := r.URL.Query()
	cookie, err := r.Cookie(browserCookie)
	if err != nil {
		http.Error(w, "请在发起登录的浏览器内完成授权。", 403)
		return
	}
	var attempt *signIn
	var id [32]byte
	g.mu.Lock()
	for hash, item := range g.login.pending {
		if time.Now().Before(item.deadline) && matches(item.state, q.Get("state")) && matches(item.browser, cookie.Value) {
			id, attempt = hash, item
			item.browser, item.state = [32]byte{}, [32]byte{}
			break
		}
	}
	corp, provider := g.login.policy.CorpID, g.login.provider
	g.mu.Unlock()
	if attempt == nil {
		http.Error(w, "登录请求已失效，请重新登录。", 403)
		return
	}
	http.SetCookie(w, loginCookie("", -1))
	code := q.Get("authCode")
	if code == "" {
		code = q.Get("code")
	}
	var until time.Time
	if code != "" && len(code) <= 2048 && q.Get("error") == "" {
		until, err = provider.verify(r.Context(), code, corp)
	}
	n, rngErr := rand.Int(rand.Reader, big.NewInt(100000000))
	g.mu.Lock()
	if g.login.pending[id] != attempt || !time.Now().Before(attempt.deadline) {
		g.mu.Unlock()
		http.Error(w, "登录请求已失效，请返回客户端重试。", 410)
		return
	}
	if err != nil || rngErr != nil || until.IsZero() {
		delete(g.login.pending, id)
		g.mu.Unlock()
		http.Error(w, "登录失败。请确认选择了指定企业，然后返回客户端重新登录。", 403)
		return
	}
	pin := fmt.Sprintf("%08d", n)
	attempt.pin, attempt.authorizedUntil = digest(pin), until
	g.mu.Unlock()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = successPage.Execute(w, pin)
}

func bearerID(r *http.Request) [32]byte {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return [32]byte{}
	}
	return digest(token)
}

func (g *gateway) finishLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PIN string `json:"pin"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256)).Decode(&in) != nil || len(in.PIN) != 8 {
		fail(w, 400, "请输入 8 位登录确认码")
		return
	}
	id := bearerID(r)
	g.mu.Lock()
	a := &g.login
	item := a.pending[id]
	now := time.Now()
	if item != nil && now.Before(item.deadline) && item.authorizedUntil.IsZero() {
		g.mu.Unlock()
		fail(w, 400, "请先在浏览器完成钉钉授权")
		return
	}
	if item == nil || !now.Before(item.deadline) || !now.Before(item.authorizedUntil) {
		delete(a.pending, id)
		g.mu.Unlock()
		fail(w, 410, "本次确认已失效，请重新授权")
		return
	}
	if !matches(item.pin, in.PIN) {
		item.attempts++
		if item.attempts >= 5 {
			delete(a.pending, id)
			g.mu.Unlock()
			fail(w, 410, "本次确认已失效，请重新授权")
			return
		}
		g.mu.Unlock()
		fail(w, 400, "确认码不正确")
		return
	}
	delete(a.pending, id)
	if len(a.leases) >= 512 {
		g.mu.Unlock()
		fail(w, 429, "登录人数已达上限")
		return
	}
	token := secret()
	key := digest(token)
	// DingTalk confirms identity once. The application issues its own
	// renewable login, independent of the provider token and pairing timeout.
	l := &lease{expires: now.Add(leaseWindow)}
	a.leases[key] = l
	l.timer = time.AfterFunc(time.Until(l.expires), func() {
		defer g.history.flush()
		g.mu.Lock()
		defer g.mu.Unlock()
		if a.leases[key] == l && !time.Now().Before(l.expires) {
			g.endLogin(key)
		}
	})
	g.mu.Unlock()
	respond(w, map[string]any{"token": token, "ttlMs": leaseWindow.Milliseconds()})
}

// All functions manipulating leases and their paired devices hold gateway.mu.
func (g *gateway) endLogin(id [32]byte) {
	if l := g.login.leases[id]; l != nil {
		l.timer.Stop()
		delete(g.login.leases, id)
		for _, p := range g.devices {
			if p.hostLogin == id || p.viewerLogin == id {
				g.remove(p)
			}
		}
	}
}

func (g *gateway) validLogin(id [32]byte) bool {
	if !g.login.policy.Enabled {
		return true
	}
	l := g.login.leases[id]
	return l != nil && time.Now().Before(l.expires)
}

func (g *gateway) validPair(p *pairing) bool {
	return g.validLogin(p.hostLogin) && (p.viewer == [32]byte{} || g.validLogin(p.viewerLogin))
}

func (g *gateway) heartbeat(w http.ResponseWriter, r *http.Request) {
	id := bearerID(r)
	g.mu.Lock()
	l := g.login.leases[id]
	now := time.Now()
	if l == nil || !now.Before(l.expires) {
		g.endLogin(id)
		g.mu.Unlock()
		fail(w, 401, "登录已失效，请重新登录")
		return
	}
	// A heartbeat restarts the idle window, it never adds days to the balance.
	l.expires = now.Add(leaseWindow)
	l.timer.Reset(time.Until(l.expires))
	g.mu.Unlock()
	respond(w, map[string]int64{"ttlMs": leaseWindow.Milliseconds()})
}

func (g *gateway) logoutClient(w http.ResponseWriter, r *http.Request) {
	id := bearerID(r)
	g.mu.Lock()
	g.endLogin(id)
	delete(g.login.pending, id)
	g.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}
