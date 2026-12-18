package session

import (
	"testing"
	"time"
)

func TestRelayPressureNeedsSustainedQueue(t *testing.T) {
	var w window
	w.reset()
	now := time.Unix(100, 0)
	// Use the same monotonic sender timeline for both sides of each ACK.
	ack := func(step, delay int, key bool) {
		now = now.Add(time.Duration(step) * time.Millisecond)
		f := flight{sent: now.Add(-time.Duration(delay) * time.Millisecond), size: 2500, avc: true, avcSync: key}
		w.observeAVC(f, now)
	}
	for range 12 {
		ack(14, 26, false)
	}
	ack(290, 300, true)
	for range 5 {
		ack(14, 130, false)
	}
	ack(32, 26, false)
	// One hold releases several delayed frames in the same read burst.
	for i := range 7 {
		step := 1
		if i == 0 {
			step = 270
		}
		ack(step, 282-i*14, false)
	}
	ack(14, 26, false)
	if w.rate != relayStartRate {
		t.Fatal("single stall cut the budget", w.rate)
	}
	for i := range 20 {
		ack(16, 55+i*2, false)
	}
	cut := relayStartRate * 3 / 4
	if w.rate != cut {
		t.Fatal("backoff or debounce", w.rate)
	}
	for range 285 {
		ack(14, 26, false)
	}
	if w.rate != cut {
		t.Fatal("premature recovery")
	}
	ack(30, 26, false)
	if w.rate != cut+relayStep {
		t.Fatal("no gradual recovery", w.rate)
	}
	w.refresh()
	if w.pressure != (relayPressure{}) || !w.healthySince.IsZero() {
		t.Fatal("stale path evidence crossed selection")
	}
}

func TestRelayPressureIgnoresFixedDelay(t *testing.T) {
	var w window
	w.reset()
	now := time.Unix(300, 0)
	for i := range 30 {
		now = now.Add(14 * time.Millisecond)
		f := flight{sent: now.Add(-time.Duration(250+i%6) * time.Millisecond), avc: true}
		w.observeAVC(f, now)
	}
	if w.rate != relayStartRate {
		t.Fatal("high but stable path classified as congestion", w.rate)
	}
	// Mid-stream propagation step: the sending and ACK cadences still match.
	now = now.Add(60 * time.Millisecond)
	for range 210 {
		now = now.Add(14 * time.Millisecond)
		w.observeAVC(flight{sent: now.Add(-310 * time.Millisecond), avc: true}, now)
	}
	if w.rate != relayStartRate || w.pressure.floor != 310*time.Millisecond {
		t.Fatal("new propagation delay was not learned", w.rate, w.pressure.floor)
	}
}

func TestRelayQueueDrainsWithoutAnIDR(t *testing.T) {
	var w window
	w.reset()
	w.keyNeeded = false
	sent := time.Unix(900, 0)
	// One ACK every 18ms for frames produced 14ms apart.
	for cycle := range 4 {
		for i := range 40 {
			sent = sent.Add(14 * time.Millisecond)
			delay := time.Duration(20+i*4) * time.Millisecond
			now := sent.Add(delay)
			w.observeAVC(flight{sent: sent, avc: true}, now)
			if cycle == 0 && i == 7 {
				if w.rate >= relayStartRate || w.rate < relayStartRate/2 || w.pressure.beforeGrowth > 50*time.Millisecond {
					t.Fatal("unbounded drain response", w.rate, w.pressure)
				}
				w.ackTime = 120 * time.Millisecond
				w.pending = []flight{{sent: now}, {sent: now}, {sent: now}, {sent: now}}
				if !w.blocked(now, 0) {
					t.Fatal("expanded the window while trying to drain it")
				}
				w.pending = nil
			}
		}
		sent = sent.Add(200 * time.Millisecond)
	}
	if w.rate != 550_000 || w.keyNeeded {
		t.Fatal("severe congestion must be bounded without forcing an IDR", w.rate)
	}
}
