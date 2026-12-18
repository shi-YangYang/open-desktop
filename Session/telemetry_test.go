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
	if actual := s.sample(2 * time.Second); actual != (measurement{RTT: 37, FPS: 24, Kbps: 1000, ElapsedSec: 3, ReceivedBytes: 250000}) {
		t.Fatal(actual)
	}
	if next := s.sample(time.Second); next != (measurement{RTT: -1, ElapsedSec: 4, ReceivedBytes: 250000}) {
		t.Fatal(next)
	}
}

func TestUsageSurvivesMissedStatsEvent(t *testing.T) {
	var s telemetry
	s.received.Add(1<<32 + 51)
	_ = s.sample(1500 * time.Millisecond) // the UI missed this event
	s.received.Add(125000)
	got := s.sample(1500 * time.Millisecond)
	if got.ElapsedSec != 3 || got.ReceivedBytes != 1<<32+125051 || got.Kbps != 667 {
		t.Fatal(got)
	}
	var reconnected telemetry
	if got := reconnected.sample(time.Second); got.ReceivedBytes != 0 || got.ElapsedSec != 1 {
		t.Fatal(got)
	}
}
