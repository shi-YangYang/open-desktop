package session

import (
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

func TestMissingFirstAck(t *testing.T) {
	var w window
	w.reset()
	start := time.Now()
	sent := 0
	for i := 1; i <= 60; i++ {
		if w.reserve(fmt.Sprint(i), 16<<10, i%30 == 1, false, start.Add(time.Duration(i)*time.Second/30)) {
			sent++
		}
	}
	fmt.Printf("30 fps, no ACK: accepted %d of 60 frames\n", sent)
	if sent != 4 || w.bytes != 64<<10 {
		t.Fatal("first ACK not bounded")
	}
}

// At 30 fps, frame five precedes the first ACK on a 180 ms path. Once
// ACKs start, a dropped reference must not freeze the rest of every GOP.
func TestRelayReferenceContinuity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var w window
		w.reset()
		ctx := t.Context()
		start := time.Now()
		for i := range 90 {
			due := start.Add(time.Duration(i) * time.Second / 30)
			time.Sleep(time.Until(due))
			id := fmt.Sprint(i)
			if !w.reserveAVC(ctx, id, 4096, i%30 == 0) {
				t.Fatalf("lost reference %d", i)
			}
			time.AfterFunc(180*time.Millisecond, func() { w.seen(id, time.Now()) })
		}
		time.Sleep(200 * time.Millisecond)
		synctest.Wait()
		if len(w.pending) != 0 || w.bytes != 0 || w.keyNeeded {
			t.Fatal("window did not drain")
		}
	})
}

func TestRelayBackpressureExit(t *testing.T) {
	for _, reason := range []string{"select", "disconnect", "timeout"} {
		t.Run(reason, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var w window
				w.reset()
				if !w.reserveAVC(ctx, "idr", 100<<10, true) {
					t.Fatal("first picture")
				}
				done := make(chan bool, 1)
				go func() { done <- w.reserveAVC(ctx, "delta", 100, false) }()
				synctest.Wait()
				w.seen("unknown", time.Now())
				synctest.Wait()
				if len(done) != 0 {
					t.Fatal("unrelated ACK released a blocked frame")
				}
				now := time.Now()
				switch reason {
				case "select":
					w.refresh()
				case "disconnect":
					cancel()
				}
				if <-done {
					t.Fatal("obsolete delta escaped")
				}
				if reason != "timeout" && !now.Equal(time.Now()) {
					t.Fatal("did not wake immediately")
				}
				if reason == "timeout" {
					if time.Since(now) > 160*time.Millisecond {
						t.Fatal("stale frame waited too long")
					}
					w.seen("idr", time.Now())
					if w.reserveAVC(ctx, "orphan", 100, false) || !w.reserveAVC(ctx, "fresh", 1024, true) {
						t.Fatal("lost reference was not repaired with an IDR")
					}
				}
			})
		})
	}
}

func TestBitrateIgnoresIsolatedIDRDelay(t *testing.T) {
	var w window
	w.reset()
	now := time.Now()
	for i, ms := range []int{260, 190, 260, 220, 250, 250, 250} {
		now = now.Add(time.Second)
		w.observe(time.Duration(ms)*time.Millisecond, 24<<10, now)
		if i < 6 && w.rate != 1_050_000 {
			t.Fatal("isolated spike triggered an encoder restart")
		}
	}
	if w.rate != 700_000 {
		t.Fatal("sustained congestion did not reduce the target")
	}
}

func TestFeedbackRecovery(t *testing.T) {
	var w window
	w.reset()
	now := time.Now()
	if w.reserve("old", 123, false, false, now) {
		t.Fatal("started on a dependent frame")
	}
	if !w.reserve("abc", 120<<10, true, false, now) || w.reserve("b", 15, false, false, now) {
		t.Fatal("IDR byte budget")
	}
	w.seen("unknown", now)
	if w.bytes != 120<<10 {
		t.Fatal("unexpected ACK advanced window")
	}
	w.seen("ABC", now.Add(300*time.Millisecond))
	if w.rate != 700000 || w.bytes != 0 || w.reserve("d", 2, false, false, now) {
		t.Fatal("invalid recovery", w.rate)
	}
	if !w.reserve("r", 400, true, false, now) || !w.reserve("s", 500, false, false, now) {
		t.Fatal("IDR did not recover")
	}
	w.seen("s", now.Add(90*time.Millisecond))
	if len(w.pending) != 0 {
		t.Fatal("cumulative ACK")
	}
	if !w.reserve("t", 20, true, false, now.Add(5*time.Second)) {
		t.Fatal("still blocked")
	}
	w.seen("t", now.Add(5050*time.Millisecond))
	if w.rate != 850000 {
		t.Fatal("missing recovery", w.rate)
	}
	if w.reserve("delta", 50, false, true, now) {
		t.Fatal("path change requires a key frame")
	}
}

func TestTabSuspendBlocksLateFramesUntilSelect(t *testing.T) {
	l := &Link{host: true, events: make(chan *Event, 4)}
	c := &connection{owner: l, ctx: context.Background()}
	c.extended.Store(true)
	c.flow.reset()
	l.active.Store(c)
	if !c.flow.reserve("first", 1024, true, true, time.Now()) {
		t.Fatal("could not start stream")
	}
	if err := c.handle(&Event{Kind: "suspend"}, false); err != nil {
		t.Fatal(err)
	}
	if l.WantsFrame() || c.flow.reserve("late", 1024, true, true, time.Now()) {
		t.Fatal("late frame entered the suspended window; viewer will not acknowledge it")
	}
	// A route failure and a queued IDR request cannot implicitly unpause.
	c.flow.reset()
	if err := c.handle(&Event{Kind: "refresh"}, false); err != nil {
		t.Fatal(err)
	}
	if l.WantsFrame() || c.flow.reserveAVC(c.ctx, "late", 1024, true) ||
		c.flow.age(time.Now().Add(10*time.Second)) != 0 {
		t.Fatal("suspended stream acquired ACK debt")
	}
	if err := c.handle(&Event{Kind: "select", Body: "$main-display"}, false); err != nil {
		t.Fatal(err)
	}
	if !l.WantsFrame() || !l.NeedsKeyframe() || c.flow.reserveAVC(c.ctx, "delta", 60, false) ||
		!c.flow.reserveAVC(c.ctx, "idr", 4096, true) {
		t.Fatal("resume did not start with an independent picture")
	}
}
