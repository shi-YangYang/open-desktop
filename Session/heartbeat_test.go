package session

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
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
			count.Add(1)
			code := []int{500, 429, 200, 401}[count.Load()-1]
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
			a.mu.Lock()
			defer a.mu.Unlock()
			if count.Load() != n || a.retrying != retrying || a.phase != phase {
				t.Fatalf("attempts=%d, retrying=%v, phase=%s", count.Load(), a.retrying, a.phase)
			}
			if n == 2 && a.expires != deadline || n == 3 && !a.expires.After(deadline) || n == 4 && a.token != "" {
				t.Fatal("outage, recovery or revocation changed the wrong state")
			}
		}
		time.Sleep(5*time.Minute + 16*time.Second)
		check(2, true, "ready")
		time.Sleep(30 * time.Second)
		check(3, false, "ready")
		time.Sleep(5 * time.Minute)
		check(4, false, "server")
	})
}
