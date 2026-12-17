package peer

import (
	"sync/atomic"
	"testing"
	"time"
)

func movingLink(t *testing.T, interval time.Duration, count int) (*Link, time.Time, *atomic.Int32) {
	t.Helper()
	p := &Link{done: make(chan struct{}), planner: newPathPlanner()}
	p.vid.packets = make(chan receivedVideo, videoQueueSize)
	calls := new(atomic.Int32)
	p.planner.BindPathWake(func() { calls.Add(1) })
	p.planner.enabled.Store(true)
	p.planner.backup.Store(true)
	last := time.Now()
	p.wire.origin = last.Add(-time.Minute)
	for i := count - 1; i >= 0; i-- {
		at := last.Add(-time.Duration(i) * interval)
		p.planner.frames.Add(1)
		p.wire.lastPacket.Store(at.Sub(p.wire.origin).Microseconds() + 1)
		if !p.vid.enqueue(receivedVideo{[]byte{1}, at, at}, true) {
			t.Fatal("enqueue")
		}
		<-p.vid.packets
	}
	return p, last, calls
}

func TestMotionGates(t *testing.T) {
	for _, tc := range []struct {
		name   string
		step   time.Duration
		count  int
		adjust func(*Link)
	}{
		{"stream-start", 33, 7, nil},
		{"sparse", 250, 12, nil},
		{"burst", 1, 12, nil},
		{"single-lane", 33, 12, func(p *Link) { p.planner.backup.Store(false) }},
		{"legacy", 33, 12, func(p *Link) { p.planner.enabled.Store(false) }},
		{"closed", 33, 12, func(p *Link) { close(p.done) }},
		{"queued", 33, 12, func(p *Link) { p.vid.packets <- receivedVideo{} }},
		{"OS already reported", 33, 12, func(p *Link) { now := time.Now(); p.planner.change.Store(&now) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, last, calls := movingLink(t, tc.step*time.Millisecond, tc.count)
			if tc.adjust != nil {
				tc.adjust(p)
			}
			if p.motionDeadline(last) != 0 || p.motionDeadline(last.Add(200*time.Millisecond)) != 0 || calls.Load() != 0 {
				t.Fatal("not gated")
			}
		})
	}
}
func TestMotionWakeOnce(t *testing.T) {
	p, last, calls := movingLink(t, 16*time.Millisecond, 20)
	if d := p.motionDeadline(last); d != motionSilence {
		t.Fatal("wrong wait", d)
	}
	p.wire.lastPacket.Add(80_000)
	if d := p.motionDeadline(last.Add(motionSilence)); d != 80*time.Millisecond {
		t.Fatal("ignored ongoing RTP", d)
	}
	at := last.Add(80*time.Millisecond + motionSilence)
	for range 20 {
		p.motionDeadline(at)
	}
	if calls.Load() != 1 || p.planner.RecheckSince() != at {
		t.Fatal("wake should be coalesced")
	}
	p.planner.frames.Add(1)
	if !p.planner.RecheckSince().IsZero() {
		t.Fatal("fresh picture must cancel the hint")
	}
	p.NetworkChanged()
	if calls.Load() != 2 || p.planner.RecheckSince().IsZero() {
		t.Fatal("hint suppressed real OS notification")
	}
}

func TestMotionReadBudget(t *testing.T) {
	p, _, calls := movingLink(t, 33*time.Millisecond, 15)
	start := time.Now()
	b, e := p.ReadVideoTimed(280)
	if e != nil || len(b) != 1 || b[0] != 0 || calls.Load() != 1 || time.Since(start) < 275*time.Millisecond {
		t.Fatalf("read ended early %v %d %s", e, calls.Load(), time.Since(start))
	}
	p, _, calls = movingLink(t, 33*time.Millisecond, 15)
	p.planner.BindPathWake(func() { calls.Add(1); close(p.done) })
	if _, e = p.ReadVideo(600); e == nil || e.Error() != "closed" || calls.Load() != 1 {
		t.Fatal("closed reader", e, calls.Load())
	}
}
