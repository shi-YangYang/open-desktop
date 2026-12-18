package session

import (
	"testing"
	"time"
)

func TestPeerMeasuredStats(t *testing.T) {
	var s telemetry
	now := time.Now()
	s.pending.Store(&probeTime{"id", now, true})
	s.observe("id", false, now.Add(time.Second))
	if s.sample(time.Second).RTT != -1 {
		t.Fatal("accepted mismatched route")
	}
	s.observe("id", true, now.Add(37*time.Millisecond))
	s.observe("id", true, now.Add(80*time.Millisecond))
	s.drawn.Add(48)
	s.received.Add(250000)
	if actual := s.sample(2 * time.Second); actual != (measurement{37, 24, 1000}) {
		t.Fatal(actual)
	}
	if next := s.sample(time.Second); next != (measurement{-1, 0, 0}) {
		t.Fatal(next)
	}
}
