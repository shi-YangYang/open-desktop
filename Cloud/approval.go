package main

import (
	"net/http"
	"time"

	"spark-sharkode/Session/devicepolicy"
)

// This is a host acknowledgement of an authenticated peer connection, never a
// consequence of an open socket, a pending call, presence or a login refresh.
func (g *gateway) approvalHeartbeat(w http.ResponseWriter, r *http.Request) {
	in, ok := readEnrollment(w, r)
	if !ok {
		return
	}
	if !g.renewApproval(r, in) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	respond(w, map[string]int64{"ttlMs": devicepolicy.ApprovalWindow.Milliseconds()})
}

// Original invitation rooms use their own ID for the mutual binding.
// Subsequent calls carry the binding ID separately from the room ID.
func (p *pairing) approvalDevice() string {
	if p.binding != "" {
		return p.binding
	}
	return p.id
}

// The caller holds g.mu. Presence or an outstanding invitation is not a live pair.
func (g *gateway) connectedPair(p *pairing, now time.Time) bool {
	return p != nil && g.validPair(p) && now.Before(p.deadline()) &&
		p.room != nil && p.room.peers[0] != nil && p.room.peers[1] != nil
}

func (g *gateway) renewApproval(r *http.Request, in enrollment) bool {
	g.registry.mu.Lock()
	defer g.registry.mu.Unlock()
	g.mu.Lock()
	defer g.mu.Unlock()

	now := time.Now()
	p := g.devices[in.Device]
	if !g.connectedPair(p, now) || !authorized(r, p.host) {
		return false
	}
	e := g.registry.entries[p.approvalDevice()]
	if e == nil || !e.rights().Allows("unattended") || e.Scope != g.scope() ||
		!e.arm.renewable || e.arm.locked || e.arm.login != p.hostLogin || !now.Before(e.arm.until) ||
		p.approvalProof != e.arm.proof || !matches(e.arm.proof, in.Secret) {
		return false
	}

	e.arm.present = true
	e.arm.until = now.Add(devicepolicy.ApprovalWindow)
	// A call starting near expiry was shortened to the old approval. Lift
	// only that restriction, not the absolute limit on a single room.
	if cap := p.created.Add(boundSessionLimit); p.automatic && p.expiry.Before(cap) {
		p.expiry = cap
		p.timer.Reset(time.Until(p.deadline()))
	}
	return true
}
