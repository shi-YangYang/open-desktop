package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"spark-sharkode/Update"
)

type adminAsset string

const sessionCookie = "spark_admin"
const sessionLifetime = 30 * time.Minute

type console struct {
	owner         *gateway
	releases      *repository
	key           [32]byte
	started       time.Time
	mu            sync.Mutex
	sessions      map[[32]byte]time.Time
	failureWindow time.Time
	failures      int
}

func (g *gateway) configureAdmin(key, dir string) error {
	if dir == "" {
		dir = "data/releases"
	}
	if err := g.loadLogin(dir); err != nil {
		return err
	}
	if err := g.loadDevices(dir); err != nil {
		return err
	}
	if key == "" {
		return nil
	}
	if len(key) < 32 || len(key) > 512 || strings.TrimSpace(key) != key || matches(g.owner, key) {
		return errors.New("SPARK_SHARKODE_ADMIN_KEY must be independent of the relay key and at least 32 characters")
	}
	store, e := newRepository(dir, update.PublicKey())
	if e != nil {
		return e
	}
	if err := g.history.open(dir); err != nil {
		return err
	}
	g.admin = &console{owner: g, releases: store, key: digest(key), started: time.Now(), sessions: map[[32]byte]time.Time{}}
	return nil
}

func fail(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	respond(w, map[string]string{"error": message})
}

func (a *console) routes(mux *http.ServeMux) {
	for _, asset := range []struct {
		path, contentType string
		body              adminAsset
	}{
		{"/admin/{$}", "text/html", adminHTML},
		{"/admin/app.js", "text/javascript", adminScript},
		{"/admin/style.css", "text/css", adminStyle},
	} {
		mux.HandleFunc("GET "+asset.path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", asset.contentType+"; charset=utf-8")
			w.Header().Set("Content-Security-Policy", "default-src 'none'; connect-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("X-Frame-Options", "DENY")
			asset.body.write(w)
		})
	}
	mux.HandleFunc("GET /v1/releases/{target}", a.releases.latest)
	mux.HandleFunc("GET /v1/releases/{target}/{sum}", a.releases.file)
	mux.HandleFunc("POST /v1/admin/login", a.protect(a.login, false))
	mux.HandleFunc("POST /v1/admin/dingtalk", a.protect(a.changeLogin, true))
	mux.HandleFunc("POST /v1/admin/logout", a.protect(a.logout, true))
	mux.HandleFunc("GET /v1/admin/audit", a.protect(a.audit, true))
	mux.HandleFunc("POST /v1/enroll/activity", a.owner.activity)
	mux.HandleFunc("GET /v1/admin/devices", a.protect(a.devices, true))
	mux.HandleFunc("POST /v1/admin/devices/{id}/policy", a.protect(a.editDevice, true))
	mux.HandleFunc("POST /v1/admin/devices/{id}/revoke", a.protect(a.editDevice, true))
	mux.HandleFunc("GET /v1/admin/device-policy", a.protect(a.access, true))
	mux.HandleFunc("POST /v1/admin/device-policy", a.protect(a.access, true))
	mux.HandleFunc("GET /v1/admin/overview", a.protect(a.overview, true))
	mux.HandleFunc("POST /v1/admin/sessions/{id}/end", a.protect(a.end, true))
	mux.HandleFunc("POST /v1/admin/releases", a.protect(a.upload, true))
	mux.HandleFunc("POST /v1/admin/releases/{target}/{version}/withdraw", a.protect(a.withdraw, true))
}

// A plain HTTP listener is only permitted on loopback. When deployed behind
// HTTPS the proxy preserves Host; a forwarded client IP is never an identity.
func localOrigin(host string) bool {
	u, e := url.Parse("http://" + host)
	return e == nil && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())
}

// Pass only the current request's fixed expiry to the overview. Polling
// the console must never extend an administrator login.
type adminExpiryKey struct{}

func (a *console) protect(next http.HandlerFunc, requireLogin bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if r.Header.Get("X-Spark-Admin") != "1" || r.Header.Get("Sec-Fetch-Site") == "cross-site" || origin != "" && origin != "https://"+r.Host && !(r.TLS == nil && localOrigin(r.Host) && origin == "http://"+r.Host) {
			fail(w, 403, "请从管理后台发起请求")
			return
		}
		if requireLogin {
			cookie, e := r.Cookie(sessionCookie)
			if e != nil {
				fail(w, 401, "请先登录")
				return
			}
			key := digest(cookie.Value)
			a.mu.Lock()
			until, found := a.sessions[key]
			valid := found && time.Now().Before(until)
			if !valid {
				delete(a.sessions, key)
			}
			a.mu.Unlock()
			if !valid {
				fail(w, 401, "登录已过期，请重新登录")
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), adminExpiryKey{}, until.UTC()))
		}
		next(w, r)
	}
}
func adminCookie(r *http.Request, value string, ttl int) *http.Cookie {
	return &http.Cookie{Name: sessionCookie, Value: value, MaxAge: ttl, HttpOnly: true, Secure: r.TLS != nil || !localOrigin(r.Host), SameSite: http.SameSiteStrictMode, Path: "/v1/admin/"}
}
func (a *console) login(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	ok := authorized(r, a.key)
	a.mu.Lock()
	if now.Sub(a.failureWindow) >= time.Minute {
		a.failureWindow = now
		a.failures = 0
	}
	if a.failures >= 20 {
		a.mu.Unlock()
		w.Header().Set("Retry-After", "60")
		fail(w, 429, "尝试次数过多，请稍后重试")
		return
	}
	if !ok {
		a.failures++
		first := a.failures == 1
		a.mu.Unlock()
		if first {
			a.owner.history.add(auditEvent{Actor: "service", Action: "login-denied"})
		}
		fail(w, 401, "管理密钥不正确")
		return
	}
	for id, expiry := range a.sessions {
		if !now.Before(expiry) {
			delete(a.sessions, id)
		}
	}
	if existing, e := r.Cookie(sessionCookie); e == nil {
		delete(a.sessions, digest(existing.Value))
	}
	if len(a.sessions) >= 32 {
		a.mu.Unlock()
		fail(w, 429, "管理会话已满")
		return
	}
	token := secret()
	a.sessions[digest(token)] = now.Add(sessionLifetime)
	a.mu.Unlock()
	a.owner.history.add(auditEvent{Actor: "admin", Tag: operatorTag(token), Action: "login"})
	http.SetCookie(w, adminCookie(r, token, int(sessionLifetime.Seconds())))
	w.WriteHeader(204)
}
func (a *console) logout(w http.ResponseWriter, r *http.Request) {
	if ck, e := r.Cookie(sessionCookie); e == nil {
		a.mu.Lock()
		delete(a.sessions, digest(ck.Value))
		a.mu.Unlock()
	}
	a.record(r, auditEvent{Action: "logout"})
	http.SetCookie(w, adminCookie(r, "", -1))
	w.WriteHeader(204)
}

func (a *console) overview(w http.ResponseWriter, r *http.Request) {
	expires, _ := r.Context().Value(adminExpiryKey{}).(time.Time)
	sessions, toViewer, toHost := a.owner.sessionSnapshot()
	fp := sha256.Sum256(a.releases.key)
	respond(w, map[string]any{
		"adminExpiresAt": expires,
		"dingtalk":       a.owner.loginOverview(),
		"sessions":       sessions, "started": a.started.UTC(), "now": time.Now().UTC(),
		"toViewer": toViewer, "toHost": toHost, "releases": a.releases.list(),
		"keyID": fmt.Sprintf("%x", fp[:8]), "version": update.Version,
	})
}

func (a *console) end(w http.ResponseWriter, r *http.Request) {
	if !a.owner.endSession(r.PathValue("id")) {
		fail(w, 404, "会话已结束")
		return
	}
	a.record(r, auditEvent{Action: "end", Room: r.PathValue("id")})
	w.WriteHeader(204)
}
