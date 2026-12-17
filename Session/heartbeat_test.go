package session

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"
)

type heartbeatStub func(*http.Request) *http.Response

func (f heartbeatStub) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func TestHeartbeatSchedule(t *testing.T) {
	for _, tt := range []struct {
		name, token  string
		life, period time.Duration
		reply        string
	}{
		{"login", "login", 24 * time.Hour, 5 * time.Minute, `{"ttlMs":86400000}`},
		{"guest", "", 2 * time.Minute, 30 * time.Second, `{"enabled":false}`},
		{"legacy", "login", 2 * time.Minute, 30 * time.Second, `{"ttlMs":120000}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				before := httpClient
				defer func() { httpClient = before }()
				var count atomic.Int32
				httpClient = &http.Client{Transport: heartbeatStub(func(r *http.Request) *http.Response {
					if (tt.token == "") != (r.URL.Path == "/v1/auth/policy") {
						t.Error("policy and heartbeat must be separate")
					}
					count.Add(1)
					time.Sleep(time.Second)
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tt.reply))}
				})}
				a := NewAccount()
				defer a.Close()
				a.server = "https://relay.example.invalid"
				start := time.Now()
				a.enter(tt.token, start.Add(tt.life))
				time.Sleep(tt.period - time.Millisecond)
				synctest.Wait()
				if count.Load() != 0 {
					t.Fatalf("early request: %d", count.Load())
				}
				time.Sleep(tt.period + 2*time.Second)
				synctest.Wait()
				a.mu.Lock()
				defer a.mu.Unlock()
				if count.Load() != 2 || a.phase != "ready" || !a.expires.Equal(start.Add(2*tt.period+tt.life)) {
					t.Fatalf("wrong cadence: %d, %s, %v", count.Load(), a.phase, a.expires)
				}
			})
		})
	}
}

func TestHeartbeatTemporaryFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		before := httpClient
		defer func() { httpClient = before }()
		var count atomic.Int32
		httpClient = &http.Client{Transport: heartbeatStub(func(r *http.Request) *http.Response {
			n := count.Add(1)
			if n == 3 {
				half := io.MultiReader(strings.NewReader(`{"ttlMs":86`), iotest.ErrReader(io.ErrUnexpectedEOF))
				return &http.Response{StatusCode: 200, Body: io.NopCloser(half)}
			}
			code := []int{500, 429, 200, 200, 401}[n-1]
			return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(`{"ttlMs":86400000}`))}
		})}
		a := NewAccount()
		defer a.Close()
		a.server = "https://relay.example.invalid"
		deadline := time.Now().Add(24 * time.Hour)
		a.enter("login", deadline)
		check := func(n int32, retrying bool, phase string) {
			t.Helper()
			synctest.Wait()
			var view struct {
				Retrying  bool
				ExpiresAt int64
			}
			if json.Unmarshal([]byte(a.Action("status", "")), &view) != nil || view.Retrying != retrying ||
				(view.ExpiresAt > 0) != (phase == "ready") {
				t.Fatal("public login state does not match the most recent renewal")
			}
			a.mu.Lock()
			defer a.mu.Unlock()
			if count.Load() != n || a.retrying != retrying || a.phase != phase {
				t.Fatalf("attempts=%d, retrying=%v, phase=%s", count.Load(), a.retrying, a.phase)
			}
			if n <= 3 && a.expires != deadline || n == 4 && !a.expires.After(deadline) || n == 5 && a.token != "" {
				t.Fatal("outage, recovery or revocation changed the wrong state")
			}
		}
		time.Sleep(5*time.Minute + 16*time.Second)
		check(2, true, "ready")
		time.Sleep(30 * time.Second)
		check(3, true, "ready")
		time.Sleep(time.Minute)
		check(4, false, "ready")
		time.Sleep(5 * time.Minute)
		check(5, false, "server")
	})
}

func TestLivePolicySwitch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		before := httpClient
		defer func() { httpClient = before }()
		httpClient = &http.Client{Transport: heartbeatStub(func(r *http.Request) *http.Response {
			if r.URL.Path == "/v1/auth/policy" {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"enabled":true}`))}
			}
			return &http.Response{StatusCode: 409, Body: http.NoBody}
		})}
		a := NewAccount()
		defer a.Close()
		a.server = "https://example.invalid"
		a.mu.Lock()
		a.enter("", time.Now().Add(policyTTL))
		guest := a.ctx
		a.mu.Unlock()
		time.Sleep(policyEvery + time.Second)
		synctest.Wait()
		var s struct {
			Phase, Server string
			ExpiresAt     int64
		}
		if json.Unmarshal([]byte(a.Action("status", "")), &s) != nil || s.Phase != "login" || s.ExpiresAt != 0 || guest.Err() == nil {
			t.Fatal("enabling login must cancel the guest grant and present sign-in")
		}
		if json.Unmarshal([]byte(a.Action("login", "")), &s) != nil || s.Phase != "server" || s.Server == "" {
			t.Fatal("policy change at sign-in must allow retry against the same relay")
		}
	})
}

func TestConfirmationDeadline(t *testing.T) {
	for _, tt := range []struct {
		name, field, op string
		window          time.Duration
	}{
		{"shorter", `,"ttlMs":90000`, "status", 90 * time.Second},
		{"legacy", "", "confirm", 5 * time.Minute},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				before := httpClient
				defer func() { httpClient = before }()
				a := NewAccount()
				defer a.Close()
				a.server, a.phase = "https://fixture.invalid", "login"
				began := time.Now()
				httpClient = &http.Client{Transport: heartbeatStub(func(r *http.Request) *http.Response {
					if r.URL.Path != "/v1/auth/dingtalk/start" {
						t.Fatal("stale confirmation reached the network")
					}
					time.Sleep(2 * time.Second)
					data := fmt.Sprintf(`{"url":"%s/v1/auth/dingtalk/authorize?request=%s","proof":%q%s}`, a.server, strings.Repeat("x", 43), strings.Repeat("y", 43), tt.field)
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}
				})}
				var view struct {
					Phase, URL, Error           string
					ConfirmExpiresAt, ExpiresAt int64
				}
				if json.Unmarshal([]byte(a.Action("login", "")), &view) != nil || view.Phase != "confirm" || view.URL == "" || view.ExpiresAt != 0 || view.ConfirmExpiresAt != began.Add(tt.window).Unix() {
					t.Fatal("wrong display deadline")
				}
				time.Sleep(tt.window - 2*time.Second - time.Millisecond)
				if a.Action("status", "") == "" || a.phase != "confirm" {
					t.Fatal("request ended early")
				}
				time.Sleep(time.Millisecond)
				if json.Unmarshal([]byte(a.Action(tt.op, "")), &view) != nil || view.Phase != "login" || view.URL != "" || view.ConfirmExpiresAt != 0 || view.Error != confirmationExpired.Error() || a.proof != "" {
					t.Fatal("expired confirmation must return to the login page")
				}
			})
		})
	}
}
