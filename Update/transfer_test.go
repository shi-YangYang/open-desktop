package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"
)

func transferFixture(t *testing.T, data []byte) (client, Manifest) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(data)
	m := Manifest{Product: Product, Target: "android-arm64", Version: "1.1.0", SHA256: hex.EncodeToString(hash[:]), Size: int64(len(data))}
	if err := m.Sign(key); err != nil {
		t.Fatal(err)
	}
	return client{target: m.Target, current: "1.0.0", key: pub}, m
}

func TestInterruptedPackage(t *testing.T) {
	raw := bytes.Repeat([]byte("synthetic update"), 65536)
	c, m := transferFixture(t, raw)
	const split = 49157
	var requests atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tag := strconv.Quote(m.SHA256)
		w.Header().Set("ETag", tag)
		w.Header().Set("Accept-Ranges", "bytes")
		if requests.Add(1) == 1 {
			w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
			w.Write(raw[:split])
			return
		}
		if r.Header.Get("Range") != "bytes=49157-" || r.Header.Get("If-Range") != tag || r.Header.Get("Accept-Encoding") != "identity" {
			t.Error("inexact continuation request")
		}
		http.ServeContent(w, r, m.Filename(), time.Time{}, bytes.NewReader(raw))
	}))
	defer srv.Close()
	c.transport = srv.Client().Transport
	task := c.transfer(t.Context(), srv.URL)
	manifest, _ := json.Marshal(m)
	file, err := task.Run(string(manifest), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(data, raw) || requests.Load() != 2 || task.Received() != int64(len(raw)) || task.Cancel() {
		t.Fatal("package did not resume intact")
	}
	t.Logf("exact HTTPS continuation from offset %d, full %d bytes verified", split, len(data))
}

type transferStub func(*http.Request) *http.Response

func (fn transferStub) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req), nil }

type stalled struct{ ctx context.Context }

func (s stalled) Read([]byte) (int, error) { <-s.ctx.Done(); return 0, s.ctx.Err() }

func TestResumeBoundaries(t *testing.T) {
	raw := []byte("abcdef")
	for _, scenario := range []string{"idle", "temporary", "withdrawn", "changed", "wrong-range", "ignored", "corrupt", "retry-limit", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			c, m := transferFixture(t, raw)
			dir := t.TempDir()
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				n := 0
				c.transport = transferStub(func(r *http.Request) *http.Response {
					n++
					h := http.Header{}
					h.Set("ETag", strconv.Quote(m.SHA256))
					h.Set("Accept-Ranges", "bytes")
					resp := &http.Response{Header: h, ContentLength: -1, StatusCode: 200}
					if n == 1 {
						var src io.Reader = bytes.NewReader(raw[:1])
						if scenario == "idle" {
							src = io.MultiReader(src, stalled{r.Context()})
						}
						resp.Body = io.NopCloser(src)
						return resp
					}
					resp.StatusCode = 206
					h.Set("Content-Range", fmt.Sprintf("bytes %d-5/6", n-1))
					tail := raw[n-1:]
					switch scenario {
					case "withdrawn":
						resp.StatusCode = http.StatusGone
					case "temporary":
						if n == 2 {
							resp.StatusCode = 503
							tail = nil
						} else {
							if r.Header.Get("Range") != "bytes=1-" {
								t.Fatal("retry moved the offset")
							}
							h.Set("Content-Range", "bytes 1-5/6")
							tail = raw[1:]
						}
					case "changed":
						h.Set("ETag", `"different"`)
					case "wrong-range":
						h.Set("Content-Range", "bytes 0-5/6")
					case "ignored":
						resp.StatusCode = 200
					case "corrupt":
						tail = []byte("xyzab")
					case "retry-limit":
						tail = tail[:1]
					}
					resp.Body = io.NopCloser(bytes.NewReader(tail))
					return resp
				})
				if scenario == "cancel" {
					time.AfterFunc(500*time.Millisecond, cancel)
				}
				start := time.Now()
				_, err := c.download(ctx, "https://relay.example.invalid", m, dir)
				if errors.Is(err, ErrWithdrawn) != (scenario == "withdrawn") {
					t.Fatalf("wrong withdrawal status: %v", err)
				}
				if scenario == "idle" {
					if err != nil || time.Since(start) != 31*time.Second || n != 2 {
						t.Fatalf("idle duration=%s count=%d err=%v", time.Since(start), n, err)
					}
					return
				}
				if scenario == "temporary" {
					if err != nil || time.Since(start) != 3*time.Second || n != 3 {
						t.Fatalf("transient duration=%s count=%d err=%v", time.Since(start), n, err)
					}
					return
				}
				want := 2
				if scenario == "retry-limit" {
					want = 3
				}
				if scenario == "cancel" {
					want = 1
				}
				entries, readErr := os.ReadDir(dir)
				if n != want || err == nil || readErr != nil || len(entries) != 0 {
					t.Fatalf("requests=%d files=%d err=%v", n, len(entries), err)
				}
			})
		})
	}
}

func TestCancelTransfer(t *testing.T) {
	raw := bytes.Repeat([]byte("unsigned synthetic data"), 4096)
	c, m := transferFixture(t, raw)
	manifest, _ := json.Marshal(m)
	const prefix = 12345
	for _, mode := range []string{"before", "button", "owner"} {
		t.Run(mode, func(t *testing.T) {
			released := make(chan struct{})
			received := make(chan struct{})
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(released)
				w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
				w.Write(raw[:prefix])
				w.(http.Flusher).Flush()
				close(received)
				<-r.Context().Done()
			}))
			defer srv.Close()
			cfg := c
			cfg.transport = srv.Client().Transport
			ctx, logout := context.WithCancel(t.Context())
			defer logout()
			job := cfg.transfer(ctx, srv.URL)
			defer job.Cancel()
			dir := t.TempDir()
			if mode == "before" && !job.Cancel() {
				t.Fatal("cancel before start rejected")
			}
			result := make(chan error, 1)
			go func() {
				filename, err := job.Run(string(manifest), dir)
				if filename != "" {
					t.Error("cancel returned a usable package")
				}
				result <- err
			}()
			if mode != "before" {
				select {
				case <-received:
				case <-time.After(3 * time.Second):
					t.Fatal("no request")
				}
				deadline := time.Now().Add(time.Second)
				for job.Received() < prefix && time.Now().Before(deadline) {
					time.Sleep(time.Millisecond)
				}
				if job.Received() != prefix {
					t.Fatal("wrong partial progress", job.Received())
				}
				if mode == "button" {
					if !job.Cancel() || job.Cancel() {
						t.Fatal("cancellation must have one winner")
					}
				} else {
					logout()
				}
				select {
				case <-released:
				case <-time.After(2 * time.Second):
					t.Fatal("server still streaming after cancellation")
				}
			}
			select {
			case err := <-result:
				if !errors.Is(err, stopped) {
					t.Fatal("wrong error", err)
				}
			case <-time.After(time.Second):
				t.Fatal("cancellation did not finish")
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatal("cancel left a partial package")
			}
			if _, err := job.Run(string(manifest), dir); err == nil || job.Cancel() {
				t.Fatal("single use job restarted")
			}
			t.Logf("%s: received=%d, no file retained", mode, job.Received())
		})
	}
}

func TestStartAndResumeShareRetryBudget(t *testing.T) {
	data := []byte("signed package")
	for _, test := range []struct {
		name     string
		status   int
		after    string
		attempts int
		delay    time.Duration
	}{
		{"gateway", 503, "", 3, 3 * time.Second},
		{"busy", 429, "3", 3, 5 * time.Second},
		{"long-pause", 503, "60", 1, 0},
		{"withdrawn", 404, "", 1, 0},
		{"denied", 403, "", 1, 0},
		{"no-first-byte", 200, "", 3, 3 * time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, m := transferFixture(t, data)
			dir := t.TempDir()
			synctest.Test(t, func(t *testing.T) {
				n := 0
				c.transport = transferStub(func(req *http.Request) *http.Response {
					n++
					h := http.Header{}
					resp := &http.Response{StatusCode: 200, Header: h, ContentLength: -1}
					var body []byte
					switch n {
					case 1:
						resp.StatusCode = test.status
						h.Set("Retry-After", test.after)
					case 2:
						if req.Header.Get("Range") != "" {
							t.Fatal("no prefix to resume")
						}
						h.Set("Accept-Ranges", "bytes")
						h.Set("ETag", strconv.Quote(m.SHA256))
						body = data[:4]
					default:
						if req.Header.Get("Range") != "bytes=4-" {
							t.Fatal("wrong offset")
						}
						resp.StatusCode = 503
					}
					resp.Body = io.NopCloser(bytes.NewReader(body))
					return resp
				})
				start := time.Now()
				_, err := c.download(t.Context(), "https://relay.example.invalid", m, dir)
				if errors.Is(err, ErrWithdrawn) != (test.name == "withdrawn") {
					t.Fatalf("wrong withdrawal status: %v", err)
				}
				files, readErr := os.ReadDir(dir)
				if err == nil || n != test.attempts || time.Since(start) != test.delay || readErr != nil || len(files) != 0 {
					t.Fatalf("requests %d, elapsed %v, files %d, err %v", n, time.Since(start), len(files), err)
				}
			})
		})
	}
}

type networkGap struct {
	http.RoundTripper
	remaining int
	initial   bool
}

func (g *networkGap) RoundTrip(req *http.Request) (*http.Response, error) {
	if g.remaining > 0 && (g.initial || req.Header.Get("Range") != "") {
		g.remaining--
		return nil, io.ErrUnexpectedEOF
	}
	return g.RoundTripper.RoundTrip(req)
}

func TestCheckDuringNetworkChange(t *testing.T) {
	c, m := transferFixture(t, []byte("update"))
	raw, _ := json.Marshal(m)
	synctest.Test(t, func(t *testing.T) {
		c.transport = &networkGap{initial: true, remaining: 3, RoundTripper: transferStub(func(r *http.Request) *http.Response {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(raw))}
		})}
		started := time.Now()
		info, err := c.check(t.Context(), "https://relay.example.invalid")
		if err != nil || info.Release == nil || *info.Release != m || time.Since(started) != 6*time.Second {
			t.Fatalf("metadata after network change: %v, elapsed=%s", err, time.Since(started))
		}
	})
}

func TestNetworkChangeDuringResume(t *testing.T) {
	data := make([]byte, healthySegment+1)
	data[healthySegment] = 1
	c, m := transferFixture(t, data)
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		// The first three attempts to resume fail before receiving headers.
		c.transport = &networkGap{remaining: 3, RoundTripper: transferStub(func(r *http.Request) *http.Response {
			w := httptest.NewRecorder()
			w.Header().Set("ETag", strconv.Quote(m.SHA256))
			if r.Header.Get("Range") == "" {
				w.Header().Set("Accept-Ranges", "bytes")
				w.Header().Set("Content-Length", strconv.Itoa(len(data)))
				w.Write(data[:healthySegment])
			} else {
				http.ServeContent(w, r, m.Filename(), time.Time{}, bytes.NewReader(data))
			}
			return w.Result()
		})}
		if _, err := c.download(t.Context(), "https://relay.example.invalid", m, dir); err != nil {
			t.Fatalf("resume after network change: %v", err)
		}
	})
}

func TestProductiveRangesRespectOverallResumeLimit(t *testing.T) {
	// Every response makes enough progress to reset the short backoff.
	// The last missing byte must not cause a ninth retry or publish a partial.
	data := make([]byte, (maxResumes+1)*healthySegment+1)
	c, m := transferFixture(t, data)
	dir := t.TempDir()
	requests := 0
	c.transport = transferStub(func(r *http.Request) *http.Response {
		offset := requests * healthySegment
		requests++
		if offset >= len(data)-1 {
			t.Fatal("exceeded the overall resume limit")
		}
		h := http.Header{}
		h.Set("ETag", strconv.Quote(m.SHA256))
		h.Set("Accept-Ranges", "bytes")
		status := http.StatusOK
		if offset > 0 {
			status = http.StatusPartialContent
			h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, len(data)-1, len(data)))
			if r.Header.Get("Range") != fmt.Sprintf("bytes=%d-", offset) {
				t.Fatal("lost download progress")
			}
		}
		return &http.Response{Header: h, StatusCode: status, ContentLength: -1,
			Body: io.NopCloser(bytes.NewReader(data[offset : offset+healthySegment]))}
	})
	synctest.Test(t, func(t *testing.T) {
		_, err := c.download(t.Context(), "https://relay.example.invalid", m, dir)
		files, readErr := os.ReadDir(dir)
		if err == nil || requests != maxResumes+1 || readErr != nil || len(files) != 0 {
			t.Fatalf("requests=%d files=%d err=%v", requests, len(files), err)
		}
	})
}

func TestCheckRetriesInterruptedMetadataOnly(t *testing.T) {
	c, m := transferFixture(t, []byte("update"))
	raw, _ := json.Marshal(m)
	for _, kind := range []string{"cut", "tampered", "canceled"} {
		t.Run(kind, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				n := 0
				c.transport = transferStub(func(req *http.Request) *http.Response {
					n++
					status := 200
					var r io.Reader = bytes.NewReader(raw)
					if n == 1 {
						switch kind {
						case "cut":
							r = io.MultiReader(bytes.NewReader(raw[:11]), iotest.ErrReader(io.ErrUnexpectedEOF))
						case "tampered":
							r = bytes.NewReader(bytes.Replace(raw, []byte("1.1.0"), []byte("1.1.1"), 1))
						case "canceled":
							status = 502
							time.AfterFunc(time.Millisecond, cancel)
						}
					}
					return &http.Response{StatusCode: status, Body: io.NopCloser(r)}
				})
				result, err := c.check(ctx, "https://relay.example.invalid")
				if kind == "cut" {
					if err != nil || n != 2 || result.Release == nil || *result.Release != m {
						t.Fatalf("truncated response: attempts %d, err %v", n, err)
					}
				} else if err == nil || n != 1 || result.Release != nil {
					t.Fatalf("invalid or canceled request was replayed: %v, calls=%d", err, n)
				}
			})
		})
	}
}
