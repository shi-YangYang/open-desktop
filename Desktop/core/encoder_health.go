package desktop

import (
	"sync"
	"time"
)

// Keep a failed encoder out of the hot capture loop. A later request may
// retry, but only after checking the packaged helper's signature hash again.
type encoderHealth struct {
	mu      sync.Mutex
	path    string
	retryAt time.Time
	reason  string
}

var localEncoder encoderHealth

func (h *encoderHealth) ready(now time.Time, verify func() string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if now.Before(h.retryAt) {
		return ""
	}
	if h.path == "" {
		h.path = verify()
		if h.path == "" {
			h.reason = "helper"
			h.retryAt = now.Add(30 * time.Second)
			return ""
		}
		h.reason = "ready"
	}
	return h.path
}
func (h *encoderHealth) failed(now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.reason = "cooldown"
	h.path = ""
	h.retryAt = now.Add(30 * time.Second)
}
func (h *encoderHealth) status() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.reason
}
