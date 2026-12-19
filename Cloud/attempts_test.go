package main

import (
	"strings"
	"testing"
	"time"

	"spark-sharkode/internal/accesscode"
)

func TestAccessCodes(t *testing.T) {
	for code, want := range map[string]bool{
		"123": false, "0123": true, "abc#12": true, "01234567": true, "ninechars": false,
		"   ": false, "x \ty": false, strings.Repeat("a", 32): true,
	} {
		if accesscode.Valid(code) != want {
			t.Errorf("unexpected acceptance for %d bytes", len(code))
		}
	}
	g := newGateway("0123")
	dir := t.TempDir()
	if g.configureAdmin("0123", dir) == nil {
		t.Fatal("shared relay and admin code")
	}
	if err := g.configureAdmin("admin123", dir); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for range 5 {
		if !g.starts.admit(now, false) {
			t.Fatal("early throttle")
		}
	}
	if g.starts.admit(now, true) || !g.admin.logins.admit(now, true) {
		t.Fatal("independent budgets")
	}
	if !g.starts.admit(now.Add(time.Minute), true) {
		t.Fatal("budget did not recover")
	}
}
