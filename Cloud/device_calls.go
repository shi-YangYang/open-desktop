package main

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"spark-sharkode/Session/devicepolicy"
	"spark-sharkode/internal/paircode"
)

const boundSessionLimit = 8 * time.Hour

type deviceCaller struct {
	side        int
	login       [32]byte
	scope       string
	policyAware bool
	rolling     bool
}

// A pending request blocks a second one until it is answered. Once approved,
// the room owns liveness even if the viewer has not collected its grant yet.
func (g *gateway) deviceBusy(e *deviceEntry, now time.Time) bool {
	if q := e.pending; q != nil && q.room == nil && now.Before(q.expires) {
		return true
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, p := range g.devices {
		if p.binding == e.ID || e.codeRequired && p.id == e.ID && g.connectedPair(p, now) {
			return true
		}
	}
	return false
}

// Keep bound callers on their original proof, display and rights. A live
// numbered share can verify a request without creating a second binding.
// The caller holds registry.mu; lock the directory before the gateway.
func (g *gateway) verifyRequest(e *deviceEntry, q *deviceRequest, code string, now time.Time) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	if e.canReturn(now) && (!g.login.policy.Enabled || g.sameAccount(e.arm.login, q.login, now)) {
		return 200
	}
	if g.login.policy.Enabled && e.HostIndex != "" {
		for _, p := range g.devices {
			if !g.waitingShare(p, now) || !p.invitation.accountShare || p.invitation.index != e.HostIndex {
				continue
			}
			if !g.sameAccount(p.hostLogin, q.login, now) {
				if code == "" {
					return 428
				}
				if !paircode.Password(code) || !p.invitation.acceptPassword(code, now) {
					return 422
				}
			}
			q.verifiedBy, q.share = p.hostLogin, p.id
			return 200
		}
		// No live share and no prior verification window: a legacy
		// binding without a host-issued code cannot authorize this call.
		if !e.codeRequired {
			return 409
		}
	}
	if e.codeRequired {
		if code == "" {
			return 428
		}
		var ok bool
		if q.verifiedBy, ok = e.code.consume(code, now); !ok {
			return 422
		}
	}
	return 200
}

// The directory lock serializes operations on a binding. Only long polls release
// it; on wake, check the request identity again before consuming the grant.
func (g *gateway) deviceCall(ctx context.Context, op string, in deviceInput, caller deviceCaller, e *deviceEntry, now time.Time) (int, any) {
	side, login := caller.side, caller.login
	rights := e.rights()
	switch op {
	case "disconnect":
		g.resetDevice(e)
		e.codeRequired = true
		return 204, nil
	case "device-code":
		if side != hostSide || !rights.Enabled || !e.codeRequired || e.canReturn(now) {
			return 403, nil
		}
		if g.deviceBusy(e, now) {
			return 409, nil
		}
		return e.issueCode(login, now)
	case "request", "accept", "collect", "automatic", "verified":
		if e.hostLocked(now) {
			return 423, devicepolicy.DesktopLocked
		}
		if !rights.Enabled || !caller.policyAware || (op == "automatic" || op == "verified") && !rights.Unattended {
			return 423, nil
		}
	case "arm":
		if in.Hours != 0 && (!rights.Enabled || !rights.Unattended) {
			return 423, nil
		}
		return g.armDevice(e, caller, in, now)
	}
	if !deviceID(in.Request) {
		return 400, nil
	}
	q := e.pending
	if op == "request" {
		if side != viewerSide || !validProof(in.Token) {
			return 403, nil
		}
		if now.Sub(e.seen[hostSide]) >= onlineWindow || ctx.Err() != nil || g.deviceBusy(e, now) {
			return 409, nil
		}
		request := &deviceRequest{
			id: in.Request, token: digest(in.Token), login: login,
			expires: now.Add(requestWindow), changed: make(chan struct{}),
		}
		if status := g.verifyRequest(e, request, in.Code, now); status != 200 {
			return status, nil
		}
		e.pending = request
		return 204, nil
	}
	if q == nil || q.id != in.Request || !now.Before(q.expires) {
		if op == "cancel" && side == viewerSide {
			return g.cancelCollected(e.ID, login, in)
		}
		return 410, nil
	}
	switch op {
	case "cancel", "collect":
		if side != viewerSide || q.login != login || !matches(q.token, in.Token) {
			return 403, nil
		}
		if op == "collect" {
			return g.collectDevice(ctx, e, q, in.Token)
		}
		e.pending = nil
		if q.room == nil {
			close(q.changed)
		} else {
			g.mu.Lock()
			g.remove(q.room)
			g.mu.Unlock()
		}
		return 204, nil
	case "accept", "automatic", "verified", "decline":
		if side != hostSide || q.room != nil {
			return 403, nil
		}
		if op == "decline" {
			e.pending = nil
			close(q.changed)
			return 204, nil
		}
		if op == "verified" || op == "accept" && (e.codeRequired || q.verifiedBy != [32]byte{}) {
			if q.verifiedBy == [32]byte{} || q.verifiedBy != login {
				return 403, nil
			}
		}
		if op == "automatic" {
			if e.arm.login != login || !e.canReturn(now) || !matches(e.arm.proof, in.Token) {
				return 403, nil
			}
		}
		return g.approveDevice(e, caller, op, rights, now)
	}
	return 400, nil
}

func (g *gateway) armDevice(e *deviceEntry, caller deviceCaller, in deviceInput, now time.Time) (int, any) {
	side, login := caller.side, caller.login
	if side != hostSide || in.Hours != 0 && !slices.Contains([]int{1, 8, 24}, in.Hours) {
		return 403, nil
	}
	if in.Hours == 0 {
		e.arm = unattended{}
		g.mu.Lock()
		for _, p := range g.devices {
			if p.binding == e.ID && p.automatic {
				g.remove(p)
			}
		}
		g.mu.Unlock()
		return 204, nil
	}
	if !validProof(in.Token) {
		return 400, nil
	}
	if e.codeRequired && (in.Request == "" || !caller.rolling || in.Hours != 24) {
		return 403, nil
	}
	arm := unattended{
		present: true,
		login:   login, proof: digest(in.Token), until: now.Add(time.Duration(in.Hours) * time.Hour),
		renewable: caller.rolling && in.Hours == 24,
	}
	if arm.renewable && in.Request != "" {
		// An attended connection may seed its own rolling window once.
		// A reconnect cannot recreate a revoked or expired grant.
		g.mu.Lock()
		p := g.devices[in.Request]
		if !g.connectedPair(p, now) || p.automatic || p.approvalDevice() != e.ID ||
			p.hostLogin != login || p.approvalProof != [32]byte{} {
			g.mu.Unlock()
			return 403, nil
		}
		if g.login.policy.Enabled && !g.sameAccount(login, p.viewerLogin, now) {
			g.mu.Unlock()
			return 423, nil
		}
		p.approvalProof = arm.proof
		e.codeRequired = true
		e.code = deviceCode{}
		g.mu.Unlock()
	}
	e.arm = arm
	if e.arm.renewable {
		return 200, map[string]bool{"renewable": true}
	}
	return 204, nil
}

// A tab can close just after collect consumed its request. Only the same
// caller with the original proof can cancel that specific room.
func (g *gateway) cancelCollected(binding string, login [32]byte, in deviceInput) (int, any) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, room := range g.devices {
		if room.binding == binding && room.request == in.Request && room.viewerLogin == login && matches(room.viewer, in.Token) {
			g.remove(room)
			return 204, nil
		}
	}
	return 410, nil
}

func (g *gateway) collectDevice(ctx context.Context, e *deviceEntry, q *deviceRequest, token string) (int, any) {
	d := &g.registry
	if q.room == nil {
		d.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-q.changed:
		case <-time.After(7 * time.Second):
		}
		d.mu.Lock()
		if e.pending != q || !time.Now().Before(q.expires) {
			return 410, nil
		}
		if q.room == nil {
			return 204, nil
		}
	}
	g.mu.Lock()
	live := g.devices[q.room.id] == q.room && g.validPair(q.room)
	g.mu.Unlock()
	e.pending = nil
	if !live {
		return 410, nil
	}
	return 200, deviceGrant(q.room, token)
}

func (g *gateway) approveDevice(e *deviceEntry, caller deviceCaller, op string, rights devicepolicy.Rights, now time.Time) (int, any) {
	q := e.pending
	login, scope := caller.login, caller.scope
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.validLogin(q.login) || !g.validLogin(login) || scope != g.scope() || g.draining {
		return 403, nil
	}
	if op == "automatic" && g.login.policy.Enabled && !g.sameAccount(login, q.login, now) {
		return 423, nil
	}
	if q.share != "" {
		p := g.devices[q.share]
		if !g.waitingShare(p, now) || p.hostLogin != login || p.invitation.index != e.HostIndex {
			e.pending = nil
			close(q.changed)
			return 410, nil
		}
	}
	if len(g.devices) >= 64 {
		return 429, nil
	}
	token := secret()
	p := &pairing{
		id: uuid.NewString(), session: uuid.NewString(), binding: e.ID, request: q.id,
		rights: rights, created: now.UTC(), expiry: now.Add(boundSessionLimit), connectBy: q.expires,
		host: digest(token), viewer: q.token, hostLogin: login, viewerLogin: q.login,
		claimed: make(chan struct{}), done: make(chan struct{}),
	}
	if op == "automatic" {
		p.automatic = true
		p.approvalProof = e.arm.proof
		if p.expiry.After(e.arm.until) {
			p.expiry = e.arm.until
		}
	}
	close(p.claimed)
	g.devices[p.id] = p
	p.timer = time.AfterFunc(time.Until(p.deadline()), func() { g.expire(p) })
	q.room = p
	close(q.changed)
	return 200, deviceGrant(p, token)
}

func deviceGrant(p *pairing, token string) any {
	return map[string]any{"device": p.id, "session": p.session, "token": token, "rights": p.rights}
}
