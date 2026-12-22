package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"spark-sharkode/internal/dinglogin"
)

const testCorp = "dingCompany01"

type dingExchange struct{ t *testing.T }

func (m dingExchange) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == "GET" && r.URL.String() == "https://api.dingtalk.com/v1.0/contact/users/me" {
		token := r.Header.Get("x-acs-dingtalk-access-token")
		if token != "private-provider-value" && token != "other-provider-value" && token != "missing-profile" {
			m.t.Error("invalid provider token")
			return nil, io.ErrUnexpectedEOF
		}
		profile := map[string]string{"private-provider-value": "mock-union", "other-provider-value": "another-union"}
		body, _ := json.Marshal(map[string]string{"unionId": profile[token]})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body))}, nil
	}
	var form map[string]string
	defer r.Body.Close()
	if r.Method != "POST" || r.URL.String() != "https://api.dingtalk.com/v1.0/oauth2/userAccessToken" ||
		json.NewDecoder(r.Body).Decode(&form) != nil || form["clientId"] != "mock-app" || form["clientSecret"] != "mock-app-secret" || form["grantType"] != "authorization_code" {
		m.t.Error("unexpected DingTalk exchange")
		return nil, io.ErrUnexpectedEOF
	}
	org, token := "dingOther", "private-provider-value"
	switch form["code"] {
	case "granted":
		org = testCorp
	case "another":
		org, token = testCorp, "other-provider-value"
	case "missing-profile":
		org, token = testCorp, "missing-profile"
	case "missing-enterprise":
		org = ""
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"expireIn":7200,"accessToken":"` + token + `","corpId":"` + org + `"}`))}, nil
}

type loginTest struct {
	t            *testing.T
	g            *gateway
	h            http.Handler
	owner, admin string
}

func newLoginTest(t *testing.T) *loginTest {
	t.Helper()
	t.Setenv("SPARK_SHARKODE_PUBLIC_URL", "https://relay.example.invalid")
	t.Setenv("SPARK_SHARKODE_DINGTALK_CLIENT_ID", "mock-app")
	t.Setenv("SPARK_SHARKODE_DINGTALK_CLIENT_SECRET", "mock-app-secret")
	c := &loginTest{t: t, owner: secret(), admin: secret()}
	c.g = newGateway(c.owner)
	if e := c.g.configureAdmin(c.admin, t.TempDir()); e != nil {
		t.Fatal(e)
	}
	c.g.login.provider.client.Transport = dingExchange{t}
	c.h = c.g.handler()
	t.Cleanup(func() {
		c.g.mu.Lock()
		defer c.g.mu.Unlock()
		for id := range c.g.login.leases {
			c.g.endLogin(id)
		}
		for _, p := range c.g.devices {
			c.g.remove(p)
		}
	})
	return c
}

func (c *loginTest) call(method, path, body, auth, login string, cookie *http.Cookie, status int) *httptest.ResponseRecorder {
	c.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if auth != "" {
		r.Header.Set("Authorization", "Bearer "+auth)
	}
	if login != "" {
		r.Header.Set("X-Spark-Session", login)
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	r.Header.Set("X-Spark-Admin", "1")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	if w.Code != status {
		c.t.Fatalf("%s %s: status %d, expected %d", method, r.URL.Path, w.Code, status)
	}
	for _, s := range []string{"mock-app-secret", "private-provider-value", "other-provider-value", "mock-union", "another-union"} {
		if strings.Contains(w.Body.String(), s) {
			c.t.Fatal("provider secret in response")
		}
	}
	return w
}

func (c *loginTest) enable() {
	c.t.Helper()
	if err := c.g.setLogin(loginPolicy{Enabled: true, CorpID: testCorp}, ""); err != nil {
		c.t.Fatal(err)
	}
}

// Exercise a complete browser round trip against a local, controlled provider.
func (c *loginTest) authorize(code string) string {
	c.t.Helper()
	w := c.call("POST", "/v1/auth/dingtalk/start", `{"port":54321}`, "", "", nil, 200)
	var start struct {
		URL, Proof string
		TTL        int64 `json:"ttlMs"`
	}
	if json.Unmarshal(w.Body.Bytes(), &start) != nil || len(start.Proof) != 43 || start.TTL != loginWindow.Milliseconds() || strings.Contains(start.URL, start.Proof) {
		c.t.Fatal("invalid sign-in request")
	}
	u, err := url.Parse(start.URL)
	if err != nil || u.Host != "relay.example.invalid" {
		c.t.Fatal("bad launch URL")
	}
	w = c.call("GET", u.RequestURI(), "", "", "", nil, 302)
	browser := w.Result().Cookies()[0]
	if !browser.Secure || !browser.HttpOnly || browser.SameSite != http.SameSiteLaxMode {
		c.t.Fatal("unbound browser")
	}
	next, err := url.Parse(w.Header().Get("Location"))
	if err != nil || next.Host != "login.dingtalk.com" || next.Query().Get("scope") != "openid corpid" || next.Query().Get("corpId") != testCorp ||
		next.Query().Get("redirect_uri") != "https://relay.example.invalid"+callbackPath {
		c.t.Fatal("bad OAuth redirect")
	}
	// Only the provider response counts; the callback query cannot assert membership.
	path := callbackPath + "?state=" + next.Query().Get("state") + "&authCode=" + code + "&corpId=" + testCorp
	c.call("GET", path, "", "", "", nil, 403)
	if code != "granted" && code != "another" {
		page := c.call("GET", path, "", "", "", browser, 403)
		if !strings.Contains(page.Body.String(), "企业不匹配") || strings.Contains(page.Body.String(), "ticket=") {
			c.t.Fatal("unexpected enterprise denial")
		}
		c.call("POST", "/v1/auth/dingtalk/finish", `{"ticket":"`+secret()+`"}`, start.Proof, "", nil, 410)
		return ""
	}
	w = c.call("GET", path, "", "", "", browser, 303)
	c.call("GET", path, "", "", "", browser, 403)
	back, err := url.Parse(w.Header().Get("Location"))
	if err != nil || back.Scheme != "http" || back.Host != "127.0.0.1:54321" || back.Path != "/dingtalk/return" ||
		back.Query().Get("state") != u.Query().Get("request") || len(back.Query().Get("ticket")) != 43 ||
		strings.Contains(back.String(), start.Proof) || strings.Contains(w.Body.String(), "确认码") {
		c.t.Fatal("invalid browser handoff")
	}
	body := `{"ticket":"` + back.Query().Get("ticket") + `"}`
	c.call("POST", "/v1/auth/dingtalk/finish", `{"ticket":"`+secret()+`"}`, start.Proof, "", nil, 403)
	c.call("POST", "/v1/auth/dingtalk/finish", body, secret(), "", nil, 410)
	w = c.call("POST", "/v1/auth/dingtalk/finish", body, start.Proof, "", nil, 200)
	c.call("POST", "/v1/auth/dingtalk/finish", body, start.Proof, "", nil, 410)
	var result struct {
		Token string
		TTL   int64 `json:"ttlMs"`
	}
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Token) != 43 || result.TTL != (24*time.Hour).Milliseconds() {
		c.t.Fatal("invalid lease")
	}
	return result.Token
}

func TestAndroidSDKLogin(t *testing.T) {
	c := newLoginTest(t)
	c.enable()
	const start = "/v1/auth/dingtalk/start"
	const finish = "/v1/auth/dingtalk/android"
	type request struct {
		Android    dinglogin.AndroidLogin
		Proof, URL string
	}
	begin := func() request {
		t.Helper()
		var r request
		w := c.call("POST", start, `{"android":true}`, "", "", nil, 200)
		if json.Unmarshal(w.Body.Bytes(), &r) != nil || r.URL != "" || r.Android.ClientID != "mock-app" ||
			len(r.Android.State) != 43 || len(r.Proof) != 43 || r.Proof == r.Android.State {
			t.Fatal("invalid native login request")
		}
		return r
	}
	result := func(r request, code string) string {
		body, _ := json.Marshal(dinglogin.AndroidResult{State: r.Android.State, AuthCode: code})
		return string(body)
	}
	c.call("POST", start, `{"android":true,"mobile":true}`, "", "", nil, 400)
	c.call("POST", start, `{"android":true,"port":54321}`, "", "", nil, 400)
	a, b := begin(), begin()
	// Neither a forwarded browser link nor the state from another device can complete this login.
	c.call("GET", "/v1/auth/dingtalk/authorize?request="+a.Android.State, "", "", "", nil, 410)
	body := result(a, "granted")
	c.call("POST", finish, body, "", "", nil, 410)
	c.call("POST", finish, body, b.Proof, "", nil, 410)
	c.call("POST", finish, result(b, "wrong-enterprise"), b.Proof, "", nil, 422)
	c.call("POST", finish, result(b, "granted"), b.Proof, "", nil, 410)
	if len(c.g.login.leases) != 0 {
		t.Fatal("a rejected callback granted access")
	}
	w := c.call("POST", finish, body, a.Proof, "", nil, 200)
	var lease struct {
		Token string
		TTL   int64 `json:"ttlMs"`
	}
	if json.Unmarshal(w.Body.Bytes(), &lease) != nil || len(lease.Token) != 43 || lease.TTL != leaseWindow.Milliseconds() {
		t.Fatal("missing native login")
	}
	c.call("POST", finish, body, a.Proof, "", nil, 410)
	c.call("POST", "/v1/auth/heartbeat", "", lease.Token, "", nil, 200)
	c.call("POST", "/v1/auth/logout", "", lease.Token, "", nil, 204)
	pending := begin()
	c.call("POST", "/v1/auth/logout", "", pending.Proof, "", nil, 204)
	c.call("POST", finish, result(pending, "granted"), pending.Proof, "", nil, 410)
	if len(c.g.login.leases) != 0 || len(c.g.login.pending) != 0 {
		t.Fatal("logout left an active session or request")
	}
}

func TestAccountDeviceLimit(t *testing.T) {
	c := newLoginTest(t)
	c.enable()
	const start = "/v1/auth/dingtalk/start"
	const finish = "/v1/auth/dingtalk/android"
	request := func(device, code string) *http.Request {
		t.Helper()
		body, _ := json.Marshal(dinglogin.Start{Android: true, Device: device})
		w := c.call("POST", start, string(body), "", "", nil, 200)
		var p struct {
			Android dinglogin.AndroidLogin
			Proof   string
		}
		if json.Unmarshal(w.Body.Bytes(), &p) != nil {
			t.Fatal("invalid pending login")
		}
		result, _ := json.Marshal(dinglogin.AndroidResult{State: p.Android.State, AuthCode: code})
		r := httptest.NewRequest("POST", finish, bytes.NewReader(result))
		r.Header.Set("Authorization", "Bearer "+p.Proof)
		r.Header.Set("Content-Type", "application/json")
		return r
	}
	signIn := func(device, code string, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		c.h.ServeHTTP(w, request(device, code))
		var reply struct{ Token, Error string }
		if w.Code != want || json.Unmarshal(w.Body.Bytes(), &reply) != nil ||
			(want == 200) != validProof(reply.Token) || want == 409 && reply.Error != dinglogin.DeviceLimit {
			t.Fatalf("sign-in returned %d, expected %d with matching response", w.Code, want)
		}
		return reply.Token
	}
	c.call("POST", start, `{"android":true,"device":"bad"}`, "", "", nil, 400)
	signIn(secret(), "missing-profile", 424)
	// Both paths count toward one limit. Legacy clients still use one slot
	// each, even though they have no installation ID.
	first := c.authorize("granted")
	device := secret()
	old := signIn(device, "granted", 200)
	for range 3 {
		signIn(secret(), "granted", 200)
	}
	signIn(secret(), "granted", 409)
	signIn("", "granted", 409)
	current := signIn(device, "granted", 200)
	c.call("POST", "/v1/auth/heartbeat", "", old, "", nil, 401)
	c.call("POST", "/v1/auth/heartbeat", "", first, "", nil, 200)
	signIn(device, "another", 200) // same enterprise and install, different account
	c.call("POST", "/v1/auth/heartbeat", "", current, "", nil, 200)
	c.call("POST", "/v1/auth/logout", "", first, "", nil, 204)
	replacement := signIn(secret(), "granted", 200)
	c.g.mu.Lock()
	c.g.login.leases[digest(replacement)].expires = time.Now().Add(-time.Second)
	c.g.mu.Unlock()
	// Two valid authorizations race for the single expired slot.
	status := make(chan int, 2)
	for range 2 {
		r := request(secret(), "granted")
		go func() {
			w := httptest.NewRecorder()
			c.h.ServeHTTP(w, r)
			status <- w.Code
		}()
	}
	a, b := <-status, <-status
	if !(a == 200 && b == 409 || a == 409 && b == 200) {
		t.Fatalf("last slot issued incorrectly: %d, %d", a, b)
	}
	c.call("POST", "/v1/auth/heartbeat", "", replacement, "", nil, 401)
}

func TestMobileLoginAndEnterpriseChange(t *testing.T) {
	c := newLoginTest(t)
	admin := c.call("POST", "/v1/admin/login", "", c.admin, "", nil, 204).Result().Cookies()[0]
	setCorp := func(id string) {
		c.call("POST", "/v1/admin/dingtalk", `{"enabled":true,"corpId":"`+id+`"}`, "", "", admin, 204)
	}
	setCorp(testCorp)
	const start = "/v1/auth/dingtalk/start"
	const finish = "/v1/auth/dingtalk/finish"
	modern := c.call("POST", start, `{"mobile":true,"openDesktop":true}`, "", "", nil, 200)
	var app struct{ Proof, ReturnTo string }
	if json.Unmarshal(modern.Body.Bytes(), &app) != nil || app.ReturnTo != "app.opendesktop.mobile://dingtalk/return" {
		t.Fatal("wrong Open Desktop return scheme")
	}
	c.call("POST", "/v1/auth/logout", "", app.Proof, "", nil, 204)
	for _, raw := range []string{"", `{"port":80}`, `{"mobile":true,"port":50000}`, `{"returnTo":"https://example.invalid"}`} {
		c.call("POST", start, raw, "", "", nil, 400)
	}
	begin := func(wantCorp string) (string, string, *http.Cookie) {
		t.Helper()
		var info struct{ URL, Proof, ReturnTo string }
		res := c.call("POST", start, `{"mobile":true}`, "", "", nil, 200)
		if json.Unmarshal(res.Body.Bytes(), &info) != nil || info.ReturnTo != "app.spark-sharkode.mobile://dingtalk/return" {
			t.Fatal("wrong mobile route")
		}
		u, _ := url.Parse(info.URL)
		page := c.call("GET", u.RequestURI(), "", "", "", nil, 302)
		loc, _ := url.Parse(page.Header().Get("Location"))
		if loc.Query().Get("corpId") != wantCorp {
			t.Fatal("wrong admin CorpId in OAuth request")
		}
		c.call("POST", finish, `{"ticket":"`+secret()+`"}`, info.Proof, "", nil, 403)
		return info.Proof, callbackPath + "?code=granted&state=" + loc.Query().Get("state"), page.Result().Cookies()[0]
	}
	receive := func() (string, string) {
		t.Helper()
		proof, path, cookie := begin(testCorp)
		page := c.call("GET", path, "", "", "", cookie, 200)
		anchor := regexp.MustCompile(`<a href="([^"]+)"`).FindStringSubmatch(page.Body.String())
		if anchor == nil || strings.Contains(page.Body.String(), proof) || strings.Contains(page.Body.String(), "确认码") {
			t.Fatal("mobile return link missing or unsafe")
		}
		urlString := html.UnescapeString(anchor[1])
		target, err := url.Parse(urlString)
		if err != nil || !strings.HasPrefix(urlString, "app.spark-sharkode.mobile://dingtalk/return?state=") ||
			!strings.Contains(html.UnescapeString(page.Body.String()), "0;url="+urlString) ||
			len(target.Query().Get("ticket")) != 43 {
			t.Fatal("mobile return path or refresh is invalid")
		}
		return proof, `{"ticket":"` + target.Query().Get("ticket") + `"}`
	}
	// A completed browser approval is not itself an application login.
	// Once its short handoff expires the user must authorize again.
	proof, body := receive()
	pending := c.g.login.pending[digest(proof)]
	if pending == nil || time.Until(pending.authorizedUntil) > time.Minute {
		t.Fatal("missing or overlong handoff")
	}
	pending.authorizedUntil = time.Now().Add(-time.Second)
	c.call("POST", finish, body, proof, "", nil, 410)
	if len(c.g.login.leases) != 0 || len(c.g.login.pending) != 0 {
		t.Fatal("expired approval must not create or retain a login")
	}
	proof, body = receive()
	var result struct{ Token string }
	ready := c.call("POST", finish, body, proof, "", nil, 200)
	if json.Unmarshal(ready.Body.Bytes(), &result) != nil || result.Token == "" {
		t.Fatal("no lease")
	}
	proof, body = receive()
	_, inFlight, cookie := begin(testCorp)
	setCorp("dingCompany02")
	c.call("POST", finish, body, proof, "", nil, 410)
	c.call("GET", inFlight, "", "", "", cookie, 403)
	c.call("POST", "/v1/auth/heartbeat", "", result.Token, "", nil, 401)
	_, mismatch, cookie := begin("dingCompany02")
	c.call("GET", mismatch+"&corpId=dingCompany02", "", "", "", cookie, 403)
	if len(c.g.login.leases) != 0 || len(c.g.login.pending) != 0 {
		t.Fatal("old enterprise still authorized")
	}
}

func TestLoginPolicy(t *testing.T) {
	c := newLoginTest(t)
	w := c.call("POST", "/v1/admin/login", "", c.admin, "", nil, 204)
	cookie := w.Result().Cookies()[0]
	path := "/v1/admin/dingtalk"
	body := `{"enabled":true,"corpId":"` + testCorp + `"}`
	c.call("POST", path, body, "", "", nil, 401)
	c.call("POST", path, "{}", "", "", cookie, 400)
	c.call("POST", path, `{"enabled":true}`, "", "", cookie, 400)
	c.g.login.provider.clientSecret = ""
	c.call("POST", path, body, "", "", cookie, 409)
	c.g.login.provider.clientSecret = "mock-app-secret"
	c.call("POST", "/v1/enroll/start", "", c.owner, "", nil, 200)
	c.call("POST", path, body, "", "", cookie, 204)
	if len(c.g.devices) != 0 {
		t.Fatal("pre-policy grants still valid")
	}
	c.call("GET", "/v1/admin/overview", "", "", "", cookie, 200)
	g := newGateway(secret())
	if err := g.configureAdmin("", c.g.admin.releases.dir); err != nil || !g.login.policy.Enabled {
		t.Fatal("login was lost with admin disabled")
	}
	c.g.login.path += "/missing"
	c.call("POST", path, `{"enabled":false}`, "", "", cookie, 500)
	if !c.g.login.policy.Enabled {
		t.Fatal("failed write changed policy")
	}
	if err := os.WriteFile(g.login.path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if g.configureAdmin("", c.g.admin.releases.dir) == nil {
		t.Fatal("corrupt login policy ignored")
	}
}

func TestDingTalkApplicationSettings(t *testing.T) {
	c := newLoginTest(t)
	for _, name := range []string{"SPARK_SHARKODE_PUBLIC_URL", "SPARK_SHARKODE_DINGTALK_CLIENT_ID", "SPARK_SHARKODE_DINGTALK_CLIENT_SECRET"} {
		t.Setenv(name, "")
	}
	dir := c.g.admin.releases.dir
	if err := c.g.loadLogin(dir); err != nil {
		t.Fatal(err)
	}
	c.g.login.provider.client.Transport = dingExchange{t}
	session := c.call("POST", "/v1/admin/login", "", c.admin, "", nil, 204).Result().Cookies()[0]
	const endpoint = "/v1/admin/dingtalk"
	const setup = `{"enabled":false,"corpId":"dingCompany01","clientId":"mock-app","clientSecret":"mock-app-secret","publicUrl":"https://relay.example.invalid/"}`
	c.call("POST", endpoint, setup, "", "", nil, 401)
	c.call("POST", endpoint, setup, "", "", session, 204)
	c.call("POST", "/v1/auth/dingtalk/start", `{"port":54321}`, "", "", nil, 409)
	overview := c.call("GET", "/v1/admin/overview", "", "", "", session, 200)
	if !strings.Contains(overview.Body.String(), `"hasClientSecret":true`) || strings.Contains(overview.Body.String(), `"clientSecret":`) {
		t.Fatal("expected a secret-presence indicator only")
	}
	raw, err := os.ReadFile(c.g.login.path)
	if err != nil || strings.Contains(string(raw), "mock-app") || strings.Contains(string(raw), "clientSecret") {
		t.Fatal("missing or unprotected application settings")
	}
	const enable = `{"enabled":true,"corpId":"dingCompany01","clientId":"mock-app","clientSecret":""}`
	c.call("POST", endpoint, enable, "", "", session, 204)
	restarted := newGateway(secret())
	if err := restarted.configureAdmin("", dir); err != nil {
		t.Fatal(err)
	}
	p := restarted.login.provider
	if !restarted.login.policy.Enabled || p.clientID != "mock-app" || p.clientSecret != "mock-app-secret" || p.callbackURL() != "https://relay.example.invalid"+callbackPath {
		t.Fatal("application settings did not survive restart without environment defaults")
	}
	public := c.call("GET", "/v1/auth/policy", "", "", "", nil, 200)
	if strings.TrimSpace(public.Body.String()) != `{"enabled":true}` {
		t.Fatal("application details exposed to clients")
	}
	token := c.authorize("granted")
	c.call("POST", "/v1/auth/dingtalk/start", `{"port":54321}`, "", "", nil, 200)
	revision, scope := c.g.login.revision, c.g.login.policy.tag()
	const rotate = `{"enabled":true,"corpId":"dingCompany01","clientSecret":"replacement-secret"}`
	c.call("POST", endpoint, rotate, "", "", session, 204)
	if len(c.g.login.pending) != 0 || c.g.login.revision == revision || c.g.login.policy.tag() != scope {
		t.Fatal("credential changes must invalidate pending sign-ins and settings drafts, not enterprise bindings")
	}
	c.call("POST", "/v1/auth/heartbeat", "", token, "", nil, 401)
	if err := c.g.setLogin(loginPolicy{}, revision); !errors.Is(err, changedPolicy) {
		t.Fatal("old revision was accepted after credential rotation")
	}
	if err := os.Remove(filepath.Join(dir, "dingtalk-app.key")); err != nil {
		t.Fatal(err)
	}
	if newGateway(secret()).configureAdmin("", dir) == nil {
		t.Fatal("missing local key must not silently disable enterprise login")
	}
}

func TestDingTalkApplicationValidation(t *testing.T) {
	c := newLoginTest(t)
	session := c.call("POST", "/v1/admin/login", "", c.admin, "", nil, 204).Result().Cookies()[0]
	const endpoint = "/v1/admin/dingtalk"
	const prefix = `{"enabled":true,"corpId":"dingCompany01",`
	for _, field := range []string{
		`"publicUrl":"http://relay.example.invalid"`, `"publicUrl":"https://relay.example.invalid/path"`,
		`"publicUrl":"https://user@relay.example.invalid"`, `"publicUrl":"https://relay.example.invalid?key=value"`,
		`"clientId":"bad id"`, `"clientSecret":"abc def"`,
	} {
		c.call("POST", endpoint, prefix+field+"}", "", "", session, 400)
	}
	c.call("POST", endpoint, prefix+`"clientId":"another-app"}`, "", "", session, 409)
	c.enable()
	old := c.g.login.provider
	revision := c.g.login.revision
	c.g.login.path = filepath.Join(c.g.login.path, "missing", "settings.json")
	c.call("POST", endpoint, prefix+`"clientSecret":"replacement-secret"}`, "", "", session, 500)
	if c.g.login.provider != old || c.g.login.revision != revision {
		t.Fatal("write failure changed live credentials or revision")
	}
}

func TestLoginOverviewAndConcurrentSettings(t *testing.T) {
	c := newLoginTest(t)
	session := c.call("POST", "/v1/admin/login", "", c.admin, "", nil, 204).Result().Cookies()[0]
	revision := c.g.loginOverview()["revision"].(string)
	apply := func(tag string, want int) {
		t.Helper()
		req := httptest.NewRequest("POST", "/v1/admin/dingtalk", strings.NewReader(`{"enabled":true,"corpId":"`+testCorp+`"}`))
		req.AddCookie(session)
		req.Header.Set("X-Spark-Admin", "1")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("If-Match", tag)
		out := httptest.NewRecorder()
		c.h.ServeHTTP(out, req)
		if out.Code != want {
			t.Fatalf("settings status %d, want %d", out.Code, want)
		}
	}
	apply(revision, 204)
	current := c.g.loginOverview()["revision"].(string)
	if revision == current {
		t.Fatal("policy edit did not advance revision")
	}
	active := c.authorize("granted")
	idle := c.authorize("granted")
	stale := c.authorize("granted")
	c.g.mu.Lock()
	c.g.login.leases[digest(idle)].expires = time.Now().Add(leaseWindow - 11*time.Minute)
	c.g.login.leases[digest(stale)].expires = time.Now().Add(-time.Second)
	c.g.mu.Unlock()
	check := func(valid, recent int) {
		t.Helper()
		data := c.g.loginOverview()
		if data["online"] != valid || data["recent"] != recent || data["revision"] != current {
			t.Fatalf("valid=%v recent=%v policyChanged=%v", data["online"], data["recent"], data["revision"] != current)
		}
	}
	check(2, 1)
	apply(revision, 412)
	if err := c.g.setLogin(loginPolicy{}, revision); !errors.Is(err, changedPolicy) {
		t.Fatal("stale dialog turned off the login requirement")
	}
	if !c.g.login.policy.Enabled {
		t.Fatal("stale write changed policy")
	}
	c.call("POST", "/v1/auth/heartbeat", "", idle, "", nil, 200)
	check(2, 2)
	c.call("POST", "/v1/auth/logout", "", active, "", nil, 204)
	check(1, 1)
}

func TestLoginFlow(t *testing.T) {
	c := newLoginTest(t)
	c.enable()
	c.authorize("wrong-enterprise")
	c.authorize("missing-enterprise")
	if len(c.g.login.leases) != 0 {
		t.Fatal("wrong enterprise accepted")
	}
	host := c.authorize("granted")
	viewer := c.authorize("granted")
	c.call("POST", "/v1/enroll/start", "", c.owner, "", nil, 403)
	c.call("POST", "/v1/enroll/start", "", secret(), host, nil, 401)
	w := c.call("POST", "/v1/enroll/start", "", c.owner, host, nil, 200)
	var grant struct{ Device, Claim string }
	if json.Unmarshal(w.Body.Bytes(), &grant) != nil {
		t.Fatal("invalid grant")
	}
	claim := `{"device":"` + grant.Device + `","secret":"` + grant.Claim + `"}`
	c.call("POST", "/v1/enroll/claim", claim, "", "", nil, 403)
	c.call("POST", "/v1/enroll/claim", claim, "", viewer, nil, 200)
	c.g.mu.Lock()
	l := c.g.login.leases[digest(host)]
	l.expires = time.Now().Add(5 * time.Second)
	p := c.g.devices[grant.Device]
	pairExpiry := p.expiry
	c.g.mu.Unlock()
	// Simulate an almost expired login and then two immediate successes.
	// Each replaces the deadline, with no cap from the 2h provider token.
	for i := 0; i < 2; i++ {
		before := time.Now()
		reply := c.call("POST", "/v1/auth/heartbeat", "", host, "", nil, 200)
		var life struct {
			TTL int64 `json:"ttlMs"`
		}
		if json.Unmarshal(reply.Body.Bytes(), &life) != nil || life.TTL != 86400000 {
			t.Fatal("heartbeat did not grant one day")
		}
		c.g.mu.Lock()
		deadline, room := l.expires, p.expiry
		c.g.mu.Unlock()
		if deadline.Before(before.Add(24*time.Hour)) || deadline.After(time.Now().Add(24*time.Hour)) || !pairExpiry.Equal(room) {
			t.Fatal("login must slide from now without extending the pairing")
		}
	}
	c.call("POST", "/v1/auth/logout", "", viewer, "", nil, 204)
	c.call("POST", "/v1/auth/heartbeat", "", viewer, "", nil, 401)
	select {
	case <-p.done:
	default:
		t.Fatal("viewer logout did not revoke pairing")
	}
	if err := c.g.setLogin(loginPolicy{}, ""); err != nil {
		t.Fatal(err)
	}
	c.call("POST", "/v1/auth/heartbeat", "", host, "", nil, 401)
	c.call("POST", "/v1/enroll/start", "", c.owner, "", nil, 200)
}

func TestLoginExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newLoginTest(t)
		c.enable()
		stale := c.authorize("granted")
		c.g.mu.Lock()
		c.g.login.leases[digest(stale)].expires = time.Now().Add(-time.Second)
		c.g.mu.Unlock()
		c.call("POST", "/v1/auth/heartbeat", "", stale, "", nil, 401)
		c.call("POST", "/v1/enroll/start", "", c.owner, stale, nil, 403)
		login := c.authorize("granted")
		c.call("POST", "/v1/enroll/start", "", c.owner, login, nil, 200)
		c.g.mu.Lock()
		var done chan struct{}
		for _, p := range c.g.devices {
			done = p.done
		}
		l := c.g.login.leases[digest(login)]
		l.expires = time.Now()
		l.timer.Reset(time.Millisecond)
		c.g.mu.Unlock()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("unattended lease did not close the session")
		}
		synctest.Wait()
		c.call("POST", "/v1/auth/heartbeat", "", login, "", nil, 401)
	})
}
