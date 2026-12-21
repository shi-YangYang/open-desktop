package main

import (
	"net/http"
	"time"

	"spark-sharkode/internal/paircode"
)

// One pending invitation has two entry points (QR or number + password).
// Neither the password nor the pairing keys go in the on-disk directory.
type numberedInvite struct {
	number, hostPublic, viewerPublic string
	password                         [32]byte
	attempts                         loginAttempts
}

func (g *gateway) share(w http.ResponseWriter, r *http.Request) {
	var in struct{ Identity, Public, Password string }
	if !readOne(http.MaxBytesReader(w, r.Body, 1024), &in) || !validProof(in.Identity) || !validProof(in.Public) ||
		(in.Password != "" && !paircode.Password(in.Password)) {
		w.WriteHeader(400)
		return
	}
	login := digest(r.Header.Get("X-Spark-Session"))
	number, scope, status := g.hostNumber(r, in.Identity, login)
	if status != 200 {
		if status == 401 && g.admin == nil {
			w.Header().Set("X-Spark-Activation", "owner")
		}
		w.WriteHeader(status)
		return
	}
	if in.Password == "" {
		var err error
		in.Password, err = numericPassword()
		if err != nil {
			w.WriteHeader(500)
			return
		}
	}
	inv := &numberedInvite{number: number, hostPublic: in.Public, password: digest(in.Password), attempts: loginAttempts{limit: 3}}
	g.mu.Lock()
	if g.scope() != scope || !g.validLogin(login) {
		g.mu.Unlock()
		w.WriteHeader(403)
		return
	}
	// A newly opened share replaces only a pending invite on this installation,
	// never a claimed or connected session.
	for _, p := range g.devices {
		if p.invitation != nil && p.invitation.number == number {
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
	reply["number"] = number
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
		valid := matches(inv.password, password)
		if !inv.attempts.admit(now, valid) || !valid {
			return nil, 422
		}
		return p.take(login, public), 200
	}
	return nil, 422
}
