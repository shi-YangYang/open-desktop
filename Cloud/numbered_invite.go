package main

import (
	"net/http"
	"strconv"
	"time"

	"spark-sharkode/Session/devicepolicy"
	"spark-sharkode/internal/paircode"
)

// The QR, password and signed-in account paths consume the same invitation.
// Neither the password nor the pairing keys go in the on-disk directory.
type numberedInvite struct {
	index, number, hostPublic, viewerPublic string
	name                                    string
	until, lastPoll                         time.Time
	accountShare                            bool
	password                                [32]byte
	attempts                                loginAttempts
}

func (g *gateway) share(w http.ResponseWriter, r *http.Request) {
	var in struct{ Identity, Public, Password, Previous string }
	if !readOne(http.MaxBytesReader(w, r.Body, 1024), &in) || !validProof(in.Identity) || !validProof(in.Public) ||
		(in.Password != "" && !paircode.Password(in.Password)) || (in.Previous != "" && !paircode.Number(in.Previous)) {
		w.WriteHeader(400)
		return
	}
	login := digest(r.Header.Get("X-Spark-Session"))
	record, scope, status := g.hostNumber(r, in.Identity, login)
	if status != 200 {
		if status == 401 && g.admin == nil {
			w.Header().Set("X-Spark-Activation", "owner")
		}
		w.WriteHeader(status)
		return
	}
	// A remembered password is valid only for the server-assigned number
	// it came with. The relay never stores a reusable plaintext password.
	if in.Password == "" || in.Previous != "" && in.Previous != record.Number {
		var err error
		in.Password, err = paircode.Fresh(in.Password)
		if err != nil {
			w.WriteHeader(500)
			return
		}
	}
	inv := &numberedInvite{index: hostIndex(scope, in.Identity), number: record.Number, until: record.Until, hostPublic: in.Public, password: digest(in.Password), attempts: loginAttempts{limit: 3}}
	g.mu.Lock()
	if g.scope() != scope || !g.validLogin(login) {
		g.mu.Unlock()
		w.WriteHeader(403)
		return
	}
	inv.accountShare = g.login.policy.Enabled && r.Header.Get(devicepolicy.AccountShareHeader) == "1"
	// A newly opened share replaces only a pending invite on this installation,
	// never a claimed or connected session.
	for _, p := range g.devices {
		if p.invitation != nil && p.invitation.index == inv.index {
			if p.viewer != [32]byte{} {
				g.mu.Unlock()
				w.WriteHeader(409)
				return
			}
			g.remove(p)
		}
	}
	reply, status := g.issueInvitation(login, inv)
	g.mu.Unlock()
	if status != 200 {
		w.WriteHeader(status)
		return
	}
	reply["number"] = record.Number
	reply["ttlMs"] = strconv.FormatInt(time.Until(record.Until).Milliseconds(), 10)
	reply["password"] = in.Password
	respond(w, reply)
}

func (g *gateway) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct{ Device, Password string }
	if !readOne(http.MaxBytesReader(w, r.Body, 512), &in) || !deviceID(in.Device) ||
		(in.Password != "" && !paircode.Password(in.Password)) {
		w.WriteHeader(400)
		return
	}
	g.mu.Lock()
	p := g.devices[in.Device]
	if p == nil || p.invitation == nil || !authorized(r, p.host) || !g.validPair(p) ||
		p.viewer != [32]byte{} || !time.Now().Before(p.deadline()) {
		g.mu.Unlock()
		w.WriteHeader(410)
		return
	}
	inv := p.invitation
	if in.Password == "" {
		for in.Password == "" || matches(inv.password, in.Password) {
			var err error
			in.Password, err = numericPassword()
			if err != nil {
				g.mu.Unlock()
				w.WriteHeader(500)
				return
			}
		}
	}
	inv.password = digest(in.Password)
	inv.attempts = loginAttempts{limit: 3}
	g.mu.Unlock()
	respond(w, map[string]string{"password": in.Password})
}

// Account claims are not empty PIN attempts. The server checks two different
// live installations of one verified DingTalk user; a matching corp is not enough.
// Caller holds gateway.mu.
func (g *gateway) sameAccount(host, viewer [32]byte, now time.Time) bool {
	h, v := g.login.leases[host], g.login.leases[viewer]
	return g.login.policy.Enabled && h != nil && v != nil && now.Before(h.expires) && now.Before(v.expires) &&
		h.account != [32]byte{} && h.account == v.account &&
		h.device != [32]byte{} && v.device != [32]byte{} && h.device != v.device
}

func (g *gateway) waitingShare(p *pairing, now time.Time) bool {
	return p != nil && p.invitation != nil && p.viewer == [32]byte{} && now.Before(p.deadline()) &&
		now.Sub(p.invitation.lastPoll) < onlineWindow && g.validPair(p)
}

// A directory row is only a hint. Recheck the invitation and login under the
// same lock as take; an old row must not survive a logout or stopped share.
func (g *gateway) joinAccount(w http.ResponseWriter, r *http.Request) {
	var in struct{ Number, Public string }
	if !readOne(http.MaxBytesReader(w, r.Body, 512), &in) || !paircode.Number(in.Number) || !validProof(in.Public) {
		w.WriteHeader(400)
		return
	}
	login := digest(r.Header.Get("X-Spark-Session"))
	g.registry.mu.Lock()
	g.mu.Lock()
	reply, status := g.claimAccount(login, in.Number, in.Public)
	g.mu.Unlock()
	g.registry.mu.Unlock()
	if status != 200 {
		w.WriteHeader(status)
		return
	}
	respond(w, reply)
}

func (g *gateway) claimAccount(login [32]byte, number, public string) (map[string]string, int) {
	if !g.login.policy.Enabled || !g.validLogin(login) {
		return nil, 403
	}
	if g.accessPolicy.BoundOnly || g.draining {
		return nil, 423
	}
	now := time.Now()
	for _, p := range g.devices {
		if !g.waitingShare(p, now) || !p.invitation.accountShare || p.invitation.number != number ||
			!g.sameAccount(p.hostLogin, login, now) {
			continue
		}
		// An existing viewer uses its binding proof and scoped permissions.
		// Unknown older restricted bindings must not be assumed unrestricted.
		for _, e := range g.registry.entries {
			if e.HostIndex == p.invitation.index && (e.viewerDevice == g.login.leases[login].device ||
				e.viewerDevice == [32]byte{} && e.rights() != devicepolicy.Default()) {
				return nil, 423
			}
		}
		return p.take(login, public), 200
	}
	return nil, 422
}

func (inv *numberedInvite) acceptPassword(password string, now time.Time) bool {
	valid := matches(inv.password, password)
	return inv.attempts.admit(now, valid) && valid
}

func (g *gateway) joinNumber(w http.ResponseWriter, r *http.Request) {
	var in struct{ Number, Password, Public string }
	if !readOne(http.MaxBytesReader(w, r.Body, 512), &in) || !paircode.Number(in.Number) || !paircode.Password(in.Password) || !validProof(in.Public) {
		w.WriteHeader(400)
		return
	}
	login := digest(r.Header.Get("X-Spark-Session"))
	g.mu.Lock()
	reply, status := g.matchNumber(login, in.Number, in.Password, in.Public)
	g.mu.Unlock()
	if status != 200 {
		w.WriteHeader(status)
		return
	}
	respond(w, reply)
}

// At most 64 rooms are live. No public lookup of registered computers.
// A bad password, unknown number and expired invite give the same response.
func (g *gateway) matchNumber(login [32]byte, number, password, public string) (map[string]string, int) {
	if !g.validLogin(login) {
		return nil, 403
	}
	if g.accessPolicy.BoundOnly {
		return nil, 423
	}
	if g.draining {
		return nil, 503
	}
	now := time.Now()
	for _, p := range g.devices {
		inv := p.invitation
		if inv == nil || inv.number != number || p.viewer != [32]byte{} || !now.Before(p.deadline()) || !g.validPair(p) {
			continue
		}
		if !inv.acceptPassword(password, now) {
			return nil, 422
		}
		return p.take(login, public), 200
	}
	return nil, 422
}
