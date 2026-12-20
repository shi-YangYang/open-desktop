package desktop

import (
	"context"
	"testing"
	"time"
)

func TestHostBarTracksPeerNotCapture(t *testing.T) {
	changes := 0
	p := panel{generation: 2, notifyBar: func() { changes++ }}
	p.hostStatus(1, hostControlling, "old host")
	if changes != 0 || p.bar.mode != hostInactive {
		t.Fatal("stale host displayed")
	}

	p.hostStatus(2, hostConnected, "connected")
	start := p.bar.since
	if start.IsZero() {
		t.Fatal("no connected time")
	}
	for _, mode := range []hostMode{hostControlling, hostConnected, hostViewing} {
		p.hostStatus(2, mode, "capture state")
		if p.bar.since != start || p.bar.mode != mode {
			t.Fatal("clock restarted during one connection")
		}
	}
	if p.bar.title(false) != "仅查看画面" || p.bar.elapsed(start.Add(3661*time.Second)) != "1:01:01" {
		t.Fatal("incorrect viewing label or duration")
	}
	p.hostStatus(2, hostInactive, "offline")
	if !p.bar.since.IsZero() || changes != 5 {
		t.Fatal("indicator stayed visible after offline")
	}
}

func TestHostBarStopsOnlyDisplayedConnection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := panel{generation: 3, cancel: cancel}
	p.hostStatus(3, hostControlling, "active")
	current := p.bar
	stale := current
	stale.since = stale.since.Add(-time.Minute)
	p.stopSharing(&stale)
	if ctx.Err() != nil || p.bar != current {
		t.Fatal("a stale click stopped the new connection")
	}
	p.hostStatus(3, hostConnected, "suspended")
	p.stopSharing(&current)
	if ctx.Err() == nil || p.bar.mode != hostInactive || p.status != "已停止共享" {
		t.Fatal("stop did not close suspended session")
	}
	p.hostStatus(3, hostControlling, "late capture")
	if p.bar.mode != hostInactive {
		t.Fatal("late event restored the indicator")
	}
}
