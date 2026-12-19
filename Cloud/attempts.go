package main

import (
	"net/http"
	"time"
)

// Each credential has its own budget, protected by its owner's mutex.
// No IP or proxy headers are needed.
type loginAttempts struct {
	limit, failures int
	until           time.Time
}

func attemptsFor(key string) loginAttempts {
	if len(key) <= 8 {
		return loginAttempts{limit: 5}
	}
	return loginAttempts{limit: 20}
}

func (a *loginAttempts) admit(now time.Time, valid bool) bool {
	if !now.Before(a.until) {
		a.until = now.Add(time.Minute)
		a.failures = 0
	}
	if a.failures >= a.limit {
		return false
	}
	if !valid {
		a.failures++
	}
	return true
}

func retryLater(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "60")
	fail(w, http.StatusTooManyRequests, "尝试次数过多，请稍后重试")
}
