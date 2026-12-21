package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"spark-sharkode/Update"
)

type consoleTester struct {
	t      *testing.T
	target string
	client *http.Client
	key    string
	cookie *http.Cookie
}

func (c *consoleTester) do(method, path, ctype string, body io.Reader, code int) []byte {
	c.t.Helper()
	req, e := http.NewRequest(method, c.target+path, body)
	if e != nil {
		c.t.Fatal(e)
	}
	if c.cookie != nil && strings.HasPrefix(path, "/v1/admin/") {
		req.AddCookie(c.cookie)
	}
	req.Header.Set("Origin", c.target)
	req.Header.Set("X-Spark-Admin", "1")
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	if path == "/v1/admin/login" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	resp, e := c.client.Do(req)
	if e != nil {
		c.t.Fatal(e)
	}
	defer resp.Body.Close()
	raw, e := io.ReadAll(resp.Body)
	if e != nil || resp.StatusCode != code {
		c.t.Fatalf("%s %s got status=%d wanted=%d err=%v", method, path, resp.StatusCode, code, e)
	}
	if path == "/v1/admin/login" && code == 204 {
		cookies := resp.Cookies()
		if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || strings.HasPrefix(c.target, "https:") && !cookies[0].Secure {
			c.t.Fatal("cookie")
		}
		c.cookie = cookies[0]
	}
	return raw
}
func packageForm(t *testing.T, manifest update.Manifest, pkg []byte) (string, *bytes.Buffer) {
	t.Helper()
	var body bytes.Buffer
	wr := multipart.NewWriter(&body)
	part, e := wr.CreateFormFile("manifest", "release.json")
	if e != nil {
		t.Fatal(e)
	}
	if e = json.NewEncoder(part).Encode(manifest); e != nil {
		t.Fatal(e)
	}
	if pkg != nil {
		part, e = wr.CreateFormFile("package", "client"+update.Extension(manifest.Target))
		if e != nil {
			t.Fatal(e)
		}
		if _, e = part.Write(pkg); e != nil {
			t.Fatal(e)
		}
	}
	if e = wr.Close(); e != nil {
		t.Fatal(e)
	}
	return wr.FormDataContentType(), &body
}

func (c *consoleTester) upload(manifest update.Manifest, pkg []byte, want int) {
	c.t.Helper()
	content, body := packageForm(c.t, manifest, pkg)
	c.do("POST", "/v1/admin/releases?version="+manifest.Version, content, body, want)
}

func TestAbortedRelease(t *testing.T) {
	dir := t.TempDir()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	repo, err := newRepository(dir, pub)
	if err != nil {
		t.Fatal(err)
	}
	admin := &console{owner: newGateway(secret()), releases: repo}
	data := []byte("test package")
	sum := sha256.Sum256(data)
	m := update.Manifest{Product: update.Product, Target: "android-arm64", Version: "1.3.0", Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
	if err = m.Sign(priv); err != nil {
		t.Fatal(err)
	}
	upload := func(ctx context.Context, want int) {
		t.Helper()
		content, body := packageForm(t, m, data)
		req := httptest.NewRequestWithContext(ctx, "POST", "/v1/admin/releases?version="+m.Version, body)
		req.Header.Set("Content-Type", content)
		resp := httptest.NewRecorder()
		admin.upload(resp, req)
		if resp.Code != want {
			t.Fatalf("status %d, want %d", resp.Code, want)
		}
	}
	// Simulate a client that finished sending bytes, then closed before publication.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	upload(ctx, 408)
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 0 || len(repo.list()) != 0 {
		t.Fatal("aborted upload leaked files or changed the index")
	}
	upload(t.Context(), 204)
	if len(repo.list()) != 1 {
		t.Fatal("aborted upload retained the publishing slot")
	}

	// Block the final metadata rename while re-listing a withdrawn version.
	if err := repo.withdraw(m.Target, m.Version); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(dir, m.Target+".json")
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(index, 0700); err != nil {
		t.Fatal(err)
	}
	upload(t.Context(), 500)
	if _, err := os.Stat(repo.object(m)); !os.IsNotExist(err) || repo.list()[0].Live {
		t.Fatal("failed re-list left a package or changed the withdrawn release")
	}
}

func TestPublicDownloadRoutes(t *testing.T) {
	g := newGateway(secret())
	h := g.handler()
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	if w := get("/"); w.Code != 302 || w.Header().Get("Location") != "/download" {
		t.Fatal("root must redirect to the download page")
	}
	if w := get("/download"); w.Code != 200 || !strings.Contains(w.Body.String(), "暂无可下载的版本") {
		t.Fatal("missing empty download page when administration is disabled")
	}
	for _, path := range []string{"/open-desktop.svg", "/download/style.css", "/download/coast.svg"} {
		if w := get(path); w.Code != 200 || w.Body.Len() == 0 {
			t.Errorf("missing asset %s", path)
		}
	}
}

func TestAdminAssets(t *testing.T) {
	get := func(h http.Handler, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	g := newGateway(secret())
	if w := get(g.handler(), "/myadmin"); w.Code != 404 {
		t.Fatalf("admin disabled: got %d", w.Code)
	}
	if err := g.configureAdmin(secret(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	h := g.handler()
	for path, mime := range map[string]string{
		"/myadmin": "text/html", "/myadmin/app.js": "text/javascript", "/myadmin/style.css": "text/css",
	} {
		w := get(h, path)
		if w.Code != 200 || w.Body.Len() == 0 || w.Header().Get("Content-Type") != mime+"; charset=utf-8" {
			t.Fatalf("%s: status=%d bytes=%d type=%q", path, w.Code, w.Body.Len(), w.Header().Get("Content-Type"))
		}
		csp := w.Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "default-src 'none';") || !strings.Contains(csp, "script-src 'self';") || !strings.Contains(csp, "style-src 'self';") {
			t.Fatalf("%s: unexpected CSP %q", path, csp)
		}
	}
	if w := get(h, "/myadmin/"); w.Code != 308 || w.Header().Get("Location") != "/myadmin" {
		t.Fatal("wrong canonical admin URL")
	}
	for _, path := range []string{"/admin", "/admin/", "/admin/app.js", "/myadmin/src/app.tsx", "/myadmin/package.json", "/myadmin/dist/app.js"} {
		if w := get(h, path); w.Code != 404 {
			t.Fatalf("%s should not be served: got %d", path, w.Code)
		}
	}
}

func TestReleaseLifecycle(t *testing.T) {
	owner, admin := secret(), secret()
	dir := t.TempDir()
	g := newGateway(owner)
	if g.configureAdmin(owner, dir) == nil {
		t.Fatal("relay key used as admin")
	}
	if err := g.configureAdmin(admin, dir); err != nil {
		t.Fatal(err)
	}
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	g.admin.releases.key = pub
	srv := httptest.NewTLSServer(g.handler())
	defer srv.Close()
	c := &consoleTester{t, srv.URL, srv.Client(), owner, nil}
	c.do("POST", "/v1/admin/login", "", nil, 401)
	c.key = admin
	c.do("POST", "/v1/admin/login", "", nil, 204)
	path := "/v1/releases/android-arm64"
	c.do("GET", path, "", nil, 204)
	payload := []byte("test-data")
	sum := sha256.Sum256(payload)
	m := update.Manifest{Product: update.Product, Target: "android-arm64", Version: "1.2.0", Notes: "test", Size: int64(len(payload)), SHA256: hex.EncodeToString(sum[:])}
	if m.Sign(priv) != nil {
		t.Fatal("sign")
	}
	bad := m
	bad.Version = "9.0.0"
	c.upload(bad, payload, 400)
	c.upload(m, []byte("mismatch!"), 400)
	for _, query := range []string{"", "?version=1.2", "?version=1.2.1", "?version=1.2.0&target=windows-amd64"} {
		content, form := packageForm(t, m, payload)
		c.do("POST", "/v1/admin/releases"+query, content, form, 400)
	}
	c.do("GET", path, "", nil, 204)
	c.upload(m, payload, 204)
	download := path + "/" + m.Version + "/manifest.json"
	original, err := json.MarshalIndent(m, "", "  ")
	if err != nil || !bytes.Equal(c.do("GET", download, "", nil, 200), append(original, '\n')) {
		t.Fatal("downloaded manifest differs from signed Release file")
	}
	page := func() string { return string(c.do("GET", "/download", "", nil, 200)) }
	if html := page(); !strings.Contains(html, path+"/"+m.SHA256) || strings.Contains(html, "/myadmin") {
		t.Fatal("the public download page should show the release, not the console")
	}
	// Reject duplicates before transferring the package.
	c.upload(m, nil, 409)
	if m2, e := update.Decode(bytes.NewReader(c.do("GET", path, "", nil, 200)), pub); e != nil || m2 != m {
		t.Fatal("published metadata")
	}
	if b := c.do("GET", path+"/"+m.SHA256, "", nil, 200); !bytes.Equal(b, payload) {
		t.Fatal("package")
	}
	stored, e := newRepository(dir, pub)
	if e != nil || len(stored.list()) != 1 || !stored.list()[0].Live {
		t.Fatal("restart", e)
	}
	lower := m
	lower.Version = "0.1.0"
	if err := lower.Sign(priv); err != nil {
		t.Fatal(err)
	}
	c.upload(lower, nil, 400)
	c.upload(lower, payload, 204)
	c.do("GET", download, "", nil, 404)
	if got, err := update.Decode(bytes.NewReader(c.do("GET", path, "", nil, 200)), pub); err != nil || got != lower {
		t.Fatal("latest publication was not offered")
	}
	c.do("POST", "/v1/admin/releases/android-arm64/1.2.0/withdraw", "", nil, 409)
	if b := c.do("GET", path+"/"+m.SHA256, "", nil, 200); !bytes.Equal(b, payload) {
		t.Fatal("stale withdrawal changed the current package")
	}
	c.do("POST", "/v1/admin/releases/android-arm64/0.1.0/withdraw", "", nil, 204)
	c.do("GET", path, "", nil, 204)
	c.do("GET", path+"/"+m.SHA256, "", nil, 404)
	c.do("GET", path+"/"+lower.Version+"/manifest.json", "", nil, 404)
	if strings.Contains(page(), m.SHA256) {
		t.Fatal("withdrawn release is still listed")
	}
	changed := lower
	changed.Notes = "different notes"
	if err := changed.Sign(priv); err != nil {
		t.Fatal(err)
	}
	c.upload(changed, payload, 409)
	c.upload(lower, payload, 204)
	c.upload(m, payload, 204)
	ios := update.Manifest{Product: update.Product, Target: "ios", Version: "1.2.0", Store: "https://testflight.apple.com/join/Ab12Cd34"}
	if ios.Sign(priv) != nil {
		t.Fatal("sign iOS")
	}
	c.upload(ios, nil, 204)
	c.do("GET", "/v1/releases/ios", "", nil, 200)
	if !strings.Contains(page(), ios.Store) {
		t.Fatal("missing iOS store link")
	}
	c.do("POST", "/v1/admin/logout", "", nil, 204)
	c.do("GET", "/v1/admin/overview", "", nil, 401)
	t.Log("signed publication in both directions, integrity rejection, restart, withdrawal, re-list, iOS link and logout passed")
}

func TestReleaseReplacement(t *testing.T) {
	dir := t.TempDir()
	g := newGateway(secret())
	admin := secret()
	if err := g.configureAdmin(admin, dir); err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	repo := g.admin.releases
	repo.key = pub
	srv := httptest.NewServer(g.handler())
	defer srv.Close()
	client := &consoleTester{t, srv.URL, srv.Client(), admin, nil}
	client.do("POST", "/v1/admin/login", "", nil, 204)
	signed := func(target, version string, body []byte) update.Manifest {
		t.Helper()
		sum := sha256.Sum256(body)
		m := update.Manifest{Product: update.Product, Target: target, Version: version, Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:])}
		if err := m.Sign(priv); err != nil {
			t.Fatal(err)
		}
		return m
	}
	oldData, newData := []byte("old package"), []byte("new package")
	old := signed("windows-amd64", "0.1.0", oldData)
	next := signed(old.Target, "0.1.1", newData)
	other := signed("linux-amd64", "0.1.0", oldData)
	client.upload(old, oldData, 204)
	client.upload(other, oldData, 204)
	stale := repo.object(signed(old.Target, "0.0.9", []byte("orphan")))
	unrelated := filepath.Join(dir, old.Target+"-manual.bin")
	for _, path := range []string{stale, unrelated} {
		if err := os.WriteFile(path, []byte("orphan"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	base := "/v1/releases/" + old.Target + "/"
	client.upload(next, oldData, 400)
	if b := client.do("GET", base+old.SHA256, "", nil, 200); !bytes.Equal(b, oldData) {
		t.Fatal("failed upload replaced a working package")
	}
	if _, err := os.Stat(stale); err != nil {
		t.Fatal("cleanup ran before publication succeeded", err)
	}

	client.upload(next, newData, 204)
	for _, path := range []string{repo.object(old), stale} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("obsolete package still present: %s", path)
		}
	}
	client.do("GET", base+old.SHA256, "", nil, 404)
	client.do("GET", base+old.Version+"/manifest.json", "", nil, 404)
	client.do("GET", base+next.Version+"/manifest.json", "", nil, 200)
	for path, want := range map[string]string{
		repo.object(next): string(newData), repo.object(other): string(oldData), unrelated: "orphan",
	} {
		if b, err := os.ReadFile(path); err != nil || string(b) != want {
			t.Fatalf("cleanup touched %s: %v", path, err)
		}
	}
	// Republishing the same bytes with a different signed version must keep the shared object.
	shared := signed(old.Target, "0.1.2", newData)
	client.upload(shared, newData, 204)
	if b := client.do("GET", base+shared.SHA256, "", nil, 200); !bytes.Equal(b, newData) {
		t.Fatal("reused package deleted")
	}
	stored, err := newRepository(dir, pub)
	if err != nil || stored.byTarget[old.Target].Manifest != shared || stored.byTarget[other.Target].Manifest != other {
		t.Fatal("unexpected published versions after restart", err)
	}
	t.Log("failed replacement kept old bytes; successful replacement removed old and orphan objects, retired both old URLs, and retained the other system and shared bytes after restart")
}

func TestAdminEndsActiveRoom(t *testing.T) {
	g, _, hostToken, viewerToken := fixture(t)
	admin := secret()
	if e := g.configureAdmin(admin, t.TempDir()); e != nil {
		t.Fatal(e)
	}
	srv := httptest.NewServer(g.handler())
	defer srv.Close()
	a := &consoleTester{t, srv.URL, srv.Client(), admin, nil}
	a.do("POST", "/v1/admin/login", "", nil, 204)
	connect := func(role, token string) *websocket.Conn {
		path := "ws" + strings.TrimPrefix(srv.URL, "http") + "/v1/preview/" + fixtureID + "/" + fixtureID + "/" + role
		d := websocket.Dialer{HandshakeTimeout: 2 * time.Second}
		s, _, e := d.Dial(path, http.Header{"Authorization": {"Bearer " + token}})
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	h := connect("host", hostToken)
	v := connect("viewer", viewerToken)
	for _, item := range []struct {
		s, d *websocket.Conn
		size int
	}{{h, v, 262144}, {v, h, 43}} {
		b := bytes.Repeat([]byte("x"), item.size)
		if e := item.s.WriteMessage(websocket.BinaryMessage, b); e != nil {
			t.Fatal(e)
		}
		item.d.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, rx, e := item.d.ReadMessage()
		if e != nil || !bytes.Equal(b, rx) {
			t.Fatal(e)
		}
	}
	var stats struct {
		Sessions         []sessionSummary
		ToViewer, ToHost uint64
	}
	limit := time.Now().Add(time.Second)
	for {
		b := a.do("GET", "/v1/admin/overview", "", nil, 200)
		if bytes.Contains(b, []byte(hostToken)) || bytes.Contains(b, []byte(viewerToken)) || json.Unmarshal(b, &stats) != nil {
			t.Fatal("metadata")
		}
		if stats.ToViewer == 262144 && stats.ToHost == 43 {
			break
		}
		if time.Now().After(limit) {
			t.Fatal(stats)
		}
		time.Sleep(time.Millisecond)
	}
	if len(stats.Sessions) != 1 || stats.Sessions[0].State != "connected" || stats.Sessions[0].ToViewer != 262144 {
		t.Fatal("active session")
	}
	a.do("POST", "/v1/admin/sessions/"+fixtureID+"/end", "", nil, 204)
	a.do("POST", "/v1/admin/sessions/"+fixtureID+"/end", "", nil, 404)
	for _, s := range []*websocket.Conn{h, v} {
		s.SetReadDeadline(time.Now().Add(time.Second))
		if _, _, e := s.ReadMessage(); e == nil || strings.Contains(e.Error(), "timeout") {
			t.Fatal("socket still open", e)
		}
	}
	b := a.do("GET", "/v1/admin/overview", "", nil, 200)
	if json.Unmarshal(b, &stats) != nil || len(stats.Sessions) != 0 {
		t.Fatal("session survived")
	}
	t.Log("262144 + 43 relay bytes counted; admin revoked one grant, both sockets closed; remaining sessions 0")
}

func TestAdminLoginDeadline(t *testing.T) {
	c := newLoginTest(t)
	start := time.Now()
	auth := c.call("POST", "/v1/admin/login", "", c.admin, "", nil, 204)
	issued := time.Now()
	cookie := auth.Result().Cookies()[0]
	var last time.Time
	for i := 0; i < 2; i++ {
		raw := c.call("GET", "/v1/admin/overview", "", "", "", cookie, 200)
		var snapshot struct{ Now, AdminExpiresAt time.Time }
		if err := json.Unmarshal(raw.Body.Bytes(), &snapshot); err != nil {
			t.Fatal(err)
		}
		end := snapshot.AdminExpiresAt
		if end.Before(start.Add(30*time.Minute)) || end.After(issued.Add(30*time.Minute)) || !snapshot.Now.Before(end) {
			t.Fatal("wrong administrator deadline")
		}
		if i > 0 && !last.Equal(end) {
			t.Fatal("overview extended administrator login")
		}
		last = end
	}
	c.call("POST", "/v1/admin/logout", "", "", "", cookie, 204)
	c.call("GET", "/v1/admin/overview", "", "", "", cookie, 401)
}
