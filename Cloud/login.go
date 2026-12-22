package main

import (
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"strings"
	"sync"
	"time"

	"spark-sharkode/internal/dinglogin"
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
	launch, browser, state, ticket [32]byte
	androidState                   [32]byte
	deadline                       time.Time
	device                         [32]byte
	verifiedLogin
	returnTo string
}

type lease struct {
	account, device [32]byte
	expires         time.Time
	timer           *time.Timer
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
	mux.HandleFunc("POST /v1/auth/dingtalk/android", g.finishAndroid)
	mux.HandleFunc("POST /v1/auth/heartbeat", g.heartbeat)
	mux.HandleFunc("POST /v1/auth/logout", g.logoutClient)
}

func (g *gateway) startLogin(w http.ResponseWriter, r *http.Request) {
	var start dinglogin.Start
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256)).Decode(&start) != nil ||
		(start.Device != "" && !validProof(start.Device)) ||
		(start != (dinglogin.Start{Android: true, Device: start.Device}) && start.Endpoint() == "") {
		fail(w, http.StatusBadRequest, "请更新客户端后重新登录")
		return
	}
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
	// Older clients have no installation ID. Each fresh authorization must
	// still occupy a distinct slot, never one shared legacy slot.
	item := &signIn{deadline: now.Add(loginWindow), device: digest(proof)}
	if start.Device != "" {
		item.device = digest(start.Device)
	}
	a.pending[digest(proof)] = item
	if start.Android {
		request := dinglogin.AndroidLogin{ClientID: a.provider.clientID, State: launch}
		item.androidState = digest(launch)
		g.mu.Unlock()
		respond(w, map[string]any{"android": request, "proof": proof, "ttlMs": loginWindow.Milliseconds()})
		return
	}
	origin := a.provider.origin
	item.launch, item.returnTo = digest(launch), start.Endpoint()
	g.mu.Unlock()
	// The native proof never enters the browser. A forwarded URL alone
	// cannot complete the login on either device.
	respond(w, map[string]any{
		"url":   origin + "/v1/auth/dingtalk/authorize?request=" + launch,
		"proof": proof, "ttlMs": loginWindow.Milliseconds(), "returnTo": start.Endpoint(),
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
			item.returnTo += "?state=" + id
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

// For mobile browsers which suppress automatic app launches, the link can
// reopen the app. The only destinations are the two fixed native endpoints.
var returnPage = template.Must(template.New("return").Parse(`<!doctype html>
<html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="refresh" content="0;url={{.URL}}">
<title>钉钉登录 · Open Desktop</title>
<style>body{font:16px/1.6 system-ui;margin:12vh auto;padding:24px;max-width:360px;color:#192742}a{color:#1664ed}</style>
<main><h1>Open Desktop</h1><p>{{.Message}}</p><a href="{{.URL}}">返回 Open Desktop</a></main></html>`))

func returnToClient(w http.ResponseWriter, r *http.Request, target, message string, status int) {
	if status == http.StatusOK && strings.HasPrefix(target, "http://127.0.0.1:") {
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	// Constructed exclusively from dinglogin.Start, server-generated random
	// values and fixed error IDs. No callback query value becomes a URL.
	_ = returnPage.Execute(w, struct {
		URL     template.URL
		Message string
	}{template.URL(target), message})
}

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
	var identity verifiedLogin
	if code != "" && len(code) <= 2048 && q.Get("error") == "" {
		identity, err = provider.verify(r.Context(), code, corp)
	}
	g.mu.Lock()
	if g.login.pending[id] != attempt || !time.Now().Before(attempt.deadline) {
		g.mu.Unlock()
		http.Error(w, "登录请求已失效，请返回客户端重试。", 410)
		return
	}
	if err != nil || !time.Now().Before(identity.authorizedUntil) {
		delete(g.login.pending, id)
		g.mu.Unlock()
		reason, message := "denied", "钉钉授权未完成，请重新登录。"
		if errors.Is(err, errWrongEnterprise) {
			reason, message = "enterprise", errWrongEnterprise.Error()
		} else if errors.Is(err, errProfileUnavailable) {
			reason, message = "identity", errProfileUnavailable.Error()
		}
		returnToClient(w, r, attempt.returnTo+"&error="+reason, message, http.StatusForbidden)
		return
	}
	ticket := secret()
	attempt.ticket, attempt.verifiedLogin = digest(ticket), identity
	g.mu.Unlock()
	returnToClient(w, r, attempt.returnTo+"&ticket="+ticket, "钉钉授权成功，正在返回客户端。", http.StatusOK)
}

func bearerID(r *http.Request) [32]byte {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return [32]byte{}
	}
	return digest(token)
}

func (g *gateway) finishLogin(w http.ResponseWriter, r *http.Request) {
	var in dinglogin.Finish
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256)).Decode(&in) != nil || len(in.Ticket) != 43 {
		fail(w, http.StatusBadRequest, "登录请求无效")
		return
	}
	id := bearerID(r)
	g.mu.Lock()
	a := &g.login
	item := a.pending[id]
	now := time.Now()
	if item == nil || !now.Before(item.deadline) || (!item.authorizedUntil.IsZero() && !now.Before(item.authorizedUntil)) {
		delete(a.pending, id)
		g.mu.Unlock()
		fail(w, http.StatusGone, "登录已过期，请重新授权")
		return
	}
	if item.authorizedUntil.IsZero() || !matches(item.ticket, in.Ticket) {
		g.mu.Unlock()
		fail(w, http.StatusForbidden, "登录请求不匹配")
		return
	}
	g.issueLogin(w, id, now)
}

// The SDK code is single-use. Claim the state before calling DingTalk, but
// keep the attempt revocable by logout and enterprise changes during the call.
func (g *gateway) finishAndroid(w http.ResponseWriter, r *http.Request) {
	var in dinglogin.AndroidResult
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil ||
		len(in.State) != 43 || in.AuthCode == "" || len(in.AuthCode) > 2048 {
		fail(w, 400, "登录请求无效")
		return
	}
	id := bearerID(r)
	g.mu.Lock()
	a := &g.login
	item := a.pending[id]
	if item == nil || !time.Now().Before(item.deadline) || !matches(item.androidState, in.State) {
		g.mu.Unlock()
		fail(w, 410, "登录请求已失效，请重新登录")
		return
	}
	item.androidState = [32]byte{}
	provider, corp := a.provider, a.policy.CorpID
	g.mu.Unlock()

	identity, err := provider.verify(r.Context(), in.AuthCode, corp)
	g.mu.Lock()
	now := time.Now()
	if a.pending[id] != item || !now.Before(item.deadline) {
		g.mu.Unlock()
		fail(w, 410, "登录已过期，请重新授权")
		return
	}
	if err != nil || !now.Before(identity.authorizedUntil) {
		delete(a.pending, id)
		g.mu.Unlock()
		if errors.Is(err, errWrongEnterprise) {
			fail(w, 422, errWrongEnterprise.Error())
		} else if errors.Is(err, errProfileUnavailable) {
			fail(w, http.StatusFailedDependency, errProfileUnavailable.Error())
		} else {
			fail(w, 403, "钉钉授权未完成，请重新登录")
		}
		return
	}
	item.verifiedLogin = identity
	g.issueLogin(w, id, now)
}

// Called with g.mu held after confirming the corresponding return channel.
// Consumes the attempt and releases the lock before writing the response.
func (g *gateway) issueLogin(w http.ResponseWriter, id [32]byte, now time.Time) {
	a := &g.login
	item := a.pending[id]
	delete(a.pending, id)
	// Count and issue under the same lock, including concurrent SDK and
	// browser returns. A re-login replaces only this account's own install.
	active := 0
	for key, l := range a.leases {
		if !now.Before(l.expires) {
			g.endLogin(key)
		} else if l.account == item.account {
			if l.device == item.device {
				g.endLogin(key)
			} else {
				active++
			}
		}
	}
	if active >= dinglogin.MaxDevices {
		g.mu.Unlock()
		fail(w, http.StatusConflict, dinglogin.DeviceLimit)
		return
	}
	if len(a.leases) >= 512 {
		g.mu.Unlock()
		fail(w, 429, "登录人数已达上限")
		return
	}
	token := secret()
	key := digest(token)
	// DingTalk confirms identity once. The application issues its own
	// renewable login, independent of the provider token and pairing timeout.
	l := &lease{account: item.account, device: item.device, expires: now.Add(leaseWindow)}
	a.leases[key] = l
	l.timer = time.AfterFunc(time.Until(l.expires), func() {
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
