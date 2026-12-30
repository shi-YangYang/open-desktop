package session

import (
	"testing"
	"time"
)

func TestPeerMeasuredStats(t *testing.T) {
	var s telemetry
	now := time.Now()
	s.usage.started = now
	s.pending.Store(&probeTime{"id", now})
	s.observe("old", now.Add(time.Second))
	if s.sample(now.Add(time.Second), time.Second).RTT != -1 {
		t.Fatal("accepted stale probe")
	}
	s.observe("id", now.Add(37*time.Millisecond))
	s.observe("id", now.Add(80*time.Millisecond))
	s.drawn.Add(48)
	s.received.Add(250000)
	if actual := s.sample(now.Add(3*time.Second), 2*time.Second); actual != (measurement{RTT: 37, FPS: 24, Kbps: 1000, ElapsedSec: 3, ReceivedBytes: 250000}) {
		t.Fatal(actual)
	}
	if next := s.sample(now.Add(4*time.Second), time.Second); next != (measurement{RTT: -1, ElapsedSec: 4, ReceivedBytes: 250000}) {
		t.Fatal(next)
	}
}

func TestUsageSurvivesMissedStatsEvent(t *testing.T) {
	var s telemetry
	now := time.Now()
	s.usage.started = now
	s.received.Add(1<<32 + 51)
	_ = s.sample(now.Add(1500*time.Millisecond), 1500*time.Millisecond) // the UI missed this event
	s.received.Add(125000)
	got := s.sample(now.Add(3*time.Second), 1500*time.Millisecond)
	if got.ElapsedSec != 3 || got.ReceivedBytes != 1<<32+125051 || got.Kbps != 667 {
		t.Fatal(got)
	}
	// Drop between samples. The new socket inherits usage, not old FPS or RTT.
	s.received.Add(1700)
	s.drawn.Add(14)
	s.result.Store(84)
	reconnected := telemetry{usage: s.finish()}
	reconnected.received.Add(1000)
	resumed := reconnected.sample(now.Add(11*time.Second), time.Second)
	if resumed != (measurement{RTT: -1, Kbps: 8, ElapsedSec: 11, ReceivedBytes: got.ReceivedBytes + 2700}) {
		t.Fatal(resumed)
	}
	var separate telemetry
	separate.usage.started = now
	if got := separate.sample(now.Add(time.Second), time.Second); got.ReceivedBytes != 0 || got.ElapsedSec != 1 {
		t.Fatal(got)
	}
}
