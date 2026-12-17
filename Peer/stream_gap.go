package peer

import "time"

// This is a hint to check consent, never a reason to nominate a pair. A
// stopped mouse can look exactly like a dead network to the media receiver.
type motionCheck struct {
	at     time.Time
	frames uint64
}

const motionSilence = 135 * time.Millisecond

// The last eight successful writes must form a sustained stream (roughly
// 12-60 fps). Neither an IDR arriving as a burst nor sparse desktop refreshes
// qualify. Reuse the existing writer history without retaining frame payloads.
func (v *videoPath) motionEnd() time.Time {
	v.writeMu.Lock()
	defer v.writeMu.Unlock()
	first := v.posted[v.next]
	if first.IsZero() {
		return time.Time{}
	}
	prev := first
	for i := 1; i < len(v.posted); i++ {
		t := v.posted[(v.next+i)%len(v.posted)]
		if delta := t.Sub(prev); delta < 0 || delta > 100*time.Millisecond {
			return time.Time{}
		}
		prev = t
	}
	if prev.Sub(first) < 85*time.Millisecond {
		return time.Time{}
	}
	return prev
}

// Split the normal blocking read once on a possible loss. No background
// polling, no extra timers per frame, no change to the caller's total timeout.
func (p *Link) motionDeadline(now time.Time) time.Duration {
	m := p.planner
	if m == nil || !m.enabled.Load() || !m.backup.Load() || len(p.vid.packets) > 0 {
		return 0
	}
	select {
	case <-p.done:
		return 0
	default:
	}
	wake := m.wake.Load()
	if wake == nil {
		return 0
	}
	if realChange := m.change.Load(); realChange != nil && now.Sub(*realChange) < 2*time.Second {
		return 0
	}
	old := m.pause.Load()
	if old != nil && now.Sub(old.at) < 5*time.Second {
		return 0
	}
	frames := m.frames.Load()
	last := p.vid.motionEnd()
	if last.IsZero() || now.Sub(last) > time.Second {
		return 0
	}
	// An incomplete picture is handled by the NACK/PLI logic while packets
	// still arrive. Do not treat slow assembly as loss of connectivity.
	if n := p.wire.lastPacket.Load(); n > 0 {
		if seen := p.wire.origin.Add(time.Duration(n-1) * time.Microsecond); seen.After(last) {
			last = seen
		}
	}
	if left := motionSilence - now.Sub(last); left > 0 {
		return left
	}
	if m.pause.CompareAndSwap(old, &motionCheck{now, frames}) {
		(*wake)()
	}
	return 0
}
