package desktop

import (
	"testing"
	"time"
)

func TestEncoderRecoveryWithoutRestart(t *testing.T) {
	var h encoderHealth
	now := time.Now()
	calls := 0
	check := func() string {
		calls++
		if calls == 2 {
			return ""
		}
		return "verified"
	}
	if h.ready(now, check) == "" || h.ready(now, check) == "" || calls != 1 {
		t.Fatal("verification cache")
	}
	h.failed(now)
	if h.ready(now.Add(29*time.Second), check) != "" || calls != 1 || h.status() != "cooldown" {
		t.Fatal("cooldown")
	}
	if h.ready(now.Add(30*time.Second), check) != "" || h.status() != "helper" {
		t.Fatal("unverified helper")
	}
	if h.ready(now.Add(time.Minute), check) == "" || calls != 3 || h.status() != "ready" {
		t.Fatal("recovery")
	}
}
