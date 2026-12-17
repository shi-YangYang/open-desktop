package update

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestSignedUpdateClient(t *testing.T) {
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	raw := []byte("a signed local test package")
	sum := sha256.Sum256(raw)
	for _, target := range []string{"darwin-arm64", "darwin-amd64", "android-arm64", "windows-amd64", "ios"} {
		t.Run(target, func(t *testing.T) {
			m := Manifest{Product: Product, Target: target, Version: "1.10.0", Notes: "网络改善", Size: int64(len(raw)), SHA256: hex.EncodeToString(sum[:])}
			if target == "ios" {
				m.Size = 0
				m.SHA256 = ""
				m.Store = "https://apps.apple.com/cn/app/id123456789"
			}
			if err := m.Sign(priv); err != nil {
				t.Fatal(err)
			}
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
					t.Error("unexpected credentials")
				}
				switch r.URL.Path {
				case "/v1/releases/" + target:
					json.NewEncoder(w).Encode(m)
				case "/v1/releases/" + target + "/" + m.SHA256:
					w.Write(raw)
				default:
					http.NotFound(w, r)
				}
			})
			srv := httptest.NewTLSServer(handler)
			defer srv.Close()
			client := client{target, "1.9.9", pub, srv.Client().Transport}
			ctx := context.Background()
			report, e := client.check(ctx, srv.URL)
			if e != nil || report.Release == nil || *report.Release != m {
				t.Fatalf("check: %+v, %v", report, e)
			}
			if target != "ios" {
				path, e := client.download(ctx, srv.URL, m, t.TempDir())
				if e != nil {
					t.Fatal(e)
				}
				b, e := os.ReadFile(path)
				if e != nil || string(b) != string(raw) || !strings.HasSuffix(path, Extension(target)) {
					t.Fatal("wrong content")
				}
			}
			for _, v := range []string{"1.10.0", "2.0.0"} {
				client.current = v
				got, e := client.check(ctx, srv.URL)
				if e != nil || got.Release != nil {
					t.Fatal("same version or downgrade offered")
				}
				if _, e = client.download(ctx, srv.URL, m, t.TempDir()); e == nil {
					t.Fatal("downgrade staged")
				}
			}
		})
	}
}
func TestBadReleaseNeverStaged(t *testing.T) {
	key, priv, _ := ed25519.GenerateKey(rand.Reader)
	h := sha256.Sum256([]byte("valid"))
	m := Manifest{Product: Product, Target: "windows-amd64", Version: "3.2.1", Size: 5, SHA256: hex.EncodeToString(h[:])}
	if e := m.Sign(priv); e != nil {
		t.Fatal(e)
	}
	tampered := m
	tampered.Notes = "changed"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/windows-amd64") {
			json.NewEncoder(w).Encode(tampered)
			return
		}
		w.Write([]byte("wrong"))
	}))
	defer srv.Close()
	c := client{"windows-amd64", "3.1.2", key, srv.Client().Transport}
	ctx := context.Background()
	dir := t.TempDir()
	if _, e := c.check(ctx, srv.URL); e == nil {
		t.Fatal("changed manifest accepted")
	}
	for _, item := range []Manifest{m, tampered} {
		if _, e := c.download(ctx, srv.URL, item, dir); e == nil {
			t.Fatal("invalid update downloaded")
		}
	}
	files, e := os.ReadDir(dir)
	if e != nil || len(files) != 0 {
		t.Fatal("invalid file retained")
	}
	m.Target = "ios"
	m.SHA256 = ""
	m.Size = 0
	m.Store = "https://example.org/test"
	if m.Sign(priv) == nil {
		t.Fatal("not an Apple store link")
	}
	m.Store = "https://testflight.apple.com/join/abcD12AB"
	if m.Sign(priv) != nil || m.Verify(key) != nil {
		t.Fatal("TestFlight invitation")
	}
	for _, v := range []string{"", "0.0.0", "1.2", "1.0.01", "1.-1.3", "1.3.0-beta", "1.2.1000", "9000.1.3"} {
		if _, e := Number(v); e == nil {
			t.Fatalf("invalid version: %s", v)
		}
	}
	for _, addr := range []string{"http://127.0.0.1", "https://name@example.com", "https://host?access=x", "https://example.com/other"} {
		if _, e := Server(addr); e == nil {
			t.Fatalf("accepted %s", addr)
		}
	}
}
