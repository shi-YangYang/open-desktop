package session

import "spark-sharkode/Session/devicepolicy"

// A hold keeps only the already-authenticated transport. A peer can announce
// support and acknowledge the pause, never request or authorize OS access.
func (c *connection) handleDesktopState(e *Event) (bool, error) {
	if c.owner.host {
		switch e.Kind {
		case "lockAware":
			if !c.extended.Load() || e.Body != "" {
				return true, badPacket
			}
			c.lockAware.Store(true)
			return true, nil
		case "parked":
			if !c.held.Load() || e.Body != "" {
				return true, badPacket
			}
			c.parked.Store(true)
			return true, nil
		}
	} else if c.lockAware.Load() {
		switch e.Kind {
		case "desktopLocked":
			if e.Body != "" || !c.held.CompareAndSwap(false, true) {
				return true, badPacket
			}
			c.frameMu.Lock()
			c.paused = true
			c.lastPicture.Store(nil)
			c.frameMu.Unlock()
			c.stats.ready.Store(false)
			if err := c.send("parked", "", nil); err != nil {
				return true, err
			}
			// Clear the desktop UI without treating a lock as a network failure.
			return true, c.deliver(&Event{Kind: "locked", Body: "电脑已锁屏，解锁后自动恢复"})
		case "desktopReady":
			if e.Body != "" || !c.held.CompareAndSwap(true, false) {
				return true, badPacket
			}
			// Revalidate the selected source and request a new keyframe.
			return true, c.deliver(&Event{Kind: "connected"})
		}
	}
	return c.held.Load(), nil
}

func (l *Link) DesktopPaused() bool {
	c := l.active.Load()
	return c != nil && c.held.Load()
}

// Called under desktopMu, which also prevents the link's event queue from
// closing while a notification is being posted. Never wait for a busy host.
func (l *Link) notifyHost(kind string) bool {
	select {
	case l.events <- &Event{Kind: kind}:
		return true
	default:
		return false
	}
}

func (l *Link) PauseForLock() bool {
	l.desktopMu.Lock()
	defer l.desktopMu.Unlock()
	c, r := l.active.Load(), l.renewal.Load()
	if !l.host || c == nil || c.ctx.Err() != nil || !c.lockAware.Load() || c.restoring || r == nil {
		return false
	}
	a := r.account
	a.mu.Lock()
	arm := a.validApproval(r.id)
	allowed := a.desktopState == devicepolicy.DesktopLocked && arm.renewable && arm.proof == r.proof
	a.mu.Unlock()
	if !allowed {
		return false
	}
	if c.held.Swap(true) {
		return true
	}
	c.flow.suspend(true)
	return l.notifyHost("desktopPause")
}

// The native owner calls this only after releasing capture and input.
func (l *Link) FinishDesktopPause() bool {
	c := l.active.Load()
	return l.host && c != nil && c.held.Load() && c.send("desktopLocked", "", nil) == nil
}

// Re-open the selected source only for the original, unexpired approval.
// The authenticated presence reply must belong to the same unlock cycle.
func (r *approvalRenewal) resumeStatus() (waiting, valid bool) {
	a := r.account
	a.mu.Lock()
	defer a.mu.Unlock()
	arm := a.validApproval(r.id)
	return a.desktopState != "", arm.renewable && arm.proof == r.proof && arm.confirmedCycle == a.desktopCycle
}

func (l *Link) ResumeAfterUnlock() {
	l.desktopMu.Lock()
	defer l.desktopMu.Unlock()
	c := l.active.Load()
	if !l.host || c == nil || c.ctx.Err() != nil || !c.held.Load() || c.restoring || !c.parked.Load() {
		return
	}
	r := l.renewal.Load()
	waiting, valid := r.resumeStatus()
	if waiting {
		// A minimized WebView may stop polling. Retry transient errors on
		// native desktop ticks, with one request at a time and a hard cap.
		if c.checking {
			return
		}
		// A stopped, held transport delivers an end event on both sides.
		if c.presenceAttempts >= 3 {
			c.stop()
			return
		}
		c.presenceAttempts++
		c.checking = true
		go func() {
			_, _ = r.account.Devices()
			l.desktopMu.Lock()
			c.checking = false
			l.desktopMu.Unlock()
		}()
		return
	}
	c.restoring = true
	if !valid || !l.notifyHost("desktopResume") {
		c.stop()
	}
}

func (l *Link) FinishDesktopResume() bool {
	l.desktopMu.Lock()
	defer l.desktopMu.Unlock()
	c := l.active.Load()
	if !l.host || c == nil || c.ctx.Err() != nil || !c.restoring {
		return false
	}
	if waiting, valid := l.renewal.Load().resumeStatus(); waiting || !valid {
		return false
	}
	c.restoring = false
	c.presenceAttempts = 0
	c.parked.Store(false)
	c.held.Store(false)
	return c.send("desktopReady", "", nil) == nil
}
