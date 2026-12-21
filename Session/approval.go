package session

import (
	"context"
	"errors"
	"time"

	"spark-sharkode/Session/devicepolicy"
)

type approval struct {
	proof          string
	display        string // retain the host-selected virtual display, never widen it on reconnect
	until          time.Time
	renewable      bool
	revoked        chan struct{}
	confirmedCycle uint64 // presence confirmed this live pair after native unlock
}

// Called with a.mu held. A local revoke takes effect even if the relay is down.
func (a *Account) discardApproval(id string) {
	if arm, ok := a.arms[id]; ok {
		delete(a.arms, id)
		close(arm.revoked)
	}
}

// A lock stops desktop access. Keep only completed, time-limited rolling
// approvals, never pending grants or a fresh deadline. A held transport
// must pass a new presence check after the OS reports an unlock.
func (a *Account) SetDesktopLocked(locked bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if locked {
		if a.desktopState != devicepolicy.DesktopLocked {
			a.desktopCycle++
		}
		a.desktopState = devicepolicy.DesktopLocked
		for id, arm := range a.arms {
			if !arm.renewable || arm.proof == "" || !time.Now().Before(arm.until) {
				a.discardApproval(id)
			}
		}
	} else if a.desktopState == devicepolicy.DesktopLocked {
		a.desktopState = devicepolicy.DesktopResumed
	}
}

func (a *Account) approvalFor(id string) approval {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.desktopState != "" {
		return approval{}
	}
	return a.validApproval(id)
}

// Called with a.mu held.
func (a *Account) validApproval(id string) approval {
	arm := a.arms[id]
	if time.Now().Before(arm.until) {
		return arm
	}
	a.discardApproval(id)
	return approval{}
}

func (a *Account) clearApproval(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.discardApproval(id)
}

func (a *Account) desktopReady() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.desktopState == ""
}

// ClearApprovals is used on a local stop, logout or application exit. Nothing
// in the persistent vault, including the binding key, can recreate these proofs.
func (a *Account) ClearApprovals() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for id := range a.arms {
		a.discardApproval(id)
	}
}

// AllowReconnect completes the host's share-and-reconnect action only after
// the peer handshake and mutual binding. A viewer cannot choose the device ID.
func (a *Account) AllowReconnect(l *Link, display string) error {
	if l == nil || !l.host || !l.Allows("unattended") {
		return noDevice
	}
	id := l.grant.binding
	if id == "" {
		id = l.grant.Device
	}
	return a.authorize(id, 24, l, display)
}

func (a *Account) AuthorizeDevice(id string, hours int) error {
	return a.authorize(id, hours, nil, "")
}

func (a *Account) authorize(id string, hours int, l *Link, display string) error {
	if hours != 0 && hours != 1 && hours != 8 && hours != 24 {
		return errors.New("请选择 1、8 或 24 小时")
	}
	d, err := a.directory()
	if err != nil {
		return err
	}
	v, err := d.lookup(id)
	if err != nil || v.Role != "host" {
		return noDevice
	}
	proof := randomDeviceToken()
	data := map[string]any{"id": id, "hours": hours, "token": proof}
	if hours == 0 {
		a.clearApproval(id)
		return enroll(d.ctx, d.endpoint, "arm", v.Token, d.token, data, nil)
	}
	ctx := d.ctx
	if l != nil {
		c := l.active.Load()
		if l.endpoint != d.endpoint || c == nil || c.ctx.Err() != nil {
			return noDevice
		}
		// One local consent per attended link. A transport retry must
		// never start a fresh window after explicit revocation.
		r := &approvalRenewal{account: a, id: id, proof: proof}
		if !l.renewal.CompareAndSwap(nil, r) {
			return noDevice
		}
		ctx = c.ctx
		data["request"] = l.grant.Device
	}

	// A pending approval has no usable proof. Local stop, unbind or
	// replacement invalidates it even when the acknowledgement is late.
	arm := approval{display: display, until: time.Now().Add(time.Duration(hours) * time.Hour), revoked: make(chan struct{})}
	a.mu.Lock()
	if a.desktopState == devicepolicy.DesktopLocked || ctx.Err() != nil {
		a.mu.Unlock()
		return noDevice
	}
	if a.arms == nil {
		a.arms = map[string]approval{}
	}
	a.discardApproval(id)
	a.arms[id] = arm
	a.mu.Unlock()
	var ack struct{ Renewable bool }
	err = enroll(ctx, d.endpoint, "arm", v.Token, d.token, data, &ack)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.arms[id].revoked != arm.revoked {
		return noDevice
	}
	if err != nil || d.ctx.Err() != nil || ctx.Err() != nil {
		a.discardApproval(id)
		if err != nil {
			return err
		}
		return noDevice
	}
	arm.proof = proof
	// Old relays return 204 and retain the fixed deadline.
	arm.renewable = hours == 24 && ack.Renewable
	a.arms[id] = arm
	if l != nil {
		go a.enforceApproval(l, id, arm)
		if arm.renewable {
			close(l.renewalReady)
		}
	}
	return nil
}

func (a *Account) OpenAuthorized(id, request string) (*Link, error) {
	d, err := a.directory()
	if err != nil {
		return nil, err
	}
	v, err := d.lookup(id)
	if err != nil || v.Role != "host" {
		return nil, noDevice
	}
	arm := a.approvalFor(id)
	if arm.proof == "" {
		return nil, noDevice
	}
	var g grant
	err = enroll(d.ctx, d.endpoint, "automatic", v.Token, d.token, map[string]string{"id": id, "request": request, "token": arm.proof}, &g)
	if err != nil {
		return nil, err
	}
	if g.Rights == nil || !g.Rights.Allows("unattended") || a.approvalFor(id).proof != arm.proof {
		return nil, noDevice
	}
	g.display = arm.display
	var renewal *approvalRenewal
	if arm.renewable {
		renewal = &approvalRenewal{account: a, id: id, proof: arm.proof}
	}
	l, err := d.join(v, g, request, renewal)
	if err != nil {
		return nil, err
	}
	go a.enforceApproval(l, id, arm)
	return l, nil
}

// Re-read the local monotonic deadline when the original timer fires. A
// successful renewal can move it; an old or replaced grant cannot revive it.
func (a *Account) enforceApproval(l *Link, id string, arm approval) {
	for {
		select {
		case <-l.ctx.Done():
			return
		case <-arm.revoked:
			l.Close()
			return
		case <-time.After(time.Until(arm.until)):
			// An old timer may fire while the transport is paused. Honor the
			// last confirmed deadline, without making the proof usable.
			a.mu.Lock()
			next := a.validApproval(id)
			a.mu.Unlock()
			if next.proof != arm.proof {
				l.Close()
				return
			}
			arm = next
		}
	}
}

// ReconnectDisplay is a local restriction, not a request from the viewer.
func (l *Link) ReconnectDisplay() string { return l.grant.display }

type approvalRenewal struct {
	account   *Account
	id, proof string
}

func (r *approvalRenewal) watch(c *connection) {
	tick := time.NewTicker(renewEvery)
	defer tick.Stop()
	for {
		if c.ctx.Err() != nil {
			return
		}
		// A parked transport is not user activity. Keep the timer, but do
		// not renew or extend the approval while desktop access is paused.
		if !c.held.Load() && r.account.approvalFor(r.id).proof == r.proof {
			r.heartbeat(c)
		}
		select {
		case <-c.ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (r *approvalRenewal) heartbeat(c *connection) {
	ctx, cancel := context.WithTimeout(c.ctx, 5*time.Second)
	defer cancel()
	sent := time.Now()
	var ack struct {
		TTL int64 `json:"ttlMs"`
	}
	err := c.owner.post(ctx, "approval-heartbeat", map[string]string{"device": c.owner.grant.Device, "secret": r.proof}, &ack)
	if err != nil || ack.TTL != devicepolicy.ApprovalWindow.Milliseconds() {
		return
	}

	// An acknowledgement cannot grant new access, undo a local stop or
	// restore an approval that expired while the request was in flight.
	a := r.account
	a.mu.Lock()
	defer a.mu.Unlock()
	arm := a.arms[r.id]
	until := sent.Add(devicepolicy.ApprovalWindow)
	if !c.held.Load() && a.desktopState == "" && ctx.Err() == nil && arm.proof == r.proof && arm.renewable &&
		time.Now().Before(arm.until) && until.After(arm.until) {
		arm.until = until
		a.arms[r.id] = arm
	}
}
