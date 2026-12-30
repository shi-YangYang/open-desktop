package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"spark-sharkode/Session/devicepolicy"
)

const reconnectWindow = 5 * time.Minute

// The HTTPS token authorizes only one role on one device. The independent
// media key in the invitation fragment never passes through this service.
type pairing struct {
	rights                 devicepolicy.Rights
	created                time.Time
	toViewer, toHost       atomic.Uint64
	id, session            string
	binding, request       string
	automatic              bool
	approvalProof          [32]byte // only the exact grant confirmed when this room opened
	registration           *registration
	invitation             *numberedInvite
	claim, host, viewer    [32]byte
	hostLogin, viewerLogin [32]byte
	claimed, done          chan struct{}
	timer                  *time.Timer
	expiry                 time.Time // original invite or absolute eight-hour cap
	connectBy              time.Time // non-zero until both peers have joined
	joins                  int
	firstJoin              int64 // server time of the first authenticated pair, not a retry
	room                   *liveRoom
}

// The original cap never moves. A failed attempt by only one side cannot
// keep an abandoned slot occupied by restarting its grace period.
func (p *pairing) deadline() time.Time {
	if !p.connectBy.IsZero() && p.connectBy.Before(p.expiry) {
		return p.connectBy
	}
	return p.expiry
}

func (p *pairing) awaitingPeers(now time.Time) {
	if !p.connectBy.IsZero() {
		return
	}
	p.connectBy = now.Add(reconnectWindow)
	p.timer.Reset(time.Until(p.deadline()))
}

func (p *pairing) joined() {
	p.joins++
	if p.joins == 1 {
		p.firstJoin = time.Now().Unix()
	}
	p.connectBy = time.Time{}
	p.timer.Reset(time.Until(p.expiry))
}

func secret() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}
func digest(s string) [32]byte { return sha256.Sum256([]byte(s)) }
func matches(expected [32]byte, s string) bool {
	got := digest(s)
	return len(s) > 0 && subtle.ConstantTimeCompare(got[:], expected[:]) == 1
}
func authorized(r *http.Request, hash [32]byte) bool {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && matches(hash, token)
}
func respond(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
func (g *gateway) begin(w http.ResponseWriter, r *http.Request) {
	ok := authorized(r, g.owner)
	g.mu.Lock()
	allowed := g.starts.admit(time.Now(), ok)
	g.mu.Unlock()
	if !allowed {
		retryLater(w)
		return
	}
	if !ok {
		w.WriteHeader(401)
		return
	}
	g.mu.Lock()
	reply, status := g.issueInvitation(digest(r.Header.Get("X-Spark-Session")), nil)
	g.mu.Unlock()
	if status != 200 {
		w.WriteHeader(status)
		return
	}
	respond(w, reply)
}

// Shared by legacy QR invitations and registered computers. Caller holds g.mu.
func (g *gateway) admission(login [32]byte) int {
	if g.draining {
		return http.StatusServiceUnavailable
	}
	if g.accessPolicy.BoundOnly {
		return 423
	}
	if !g.validLogin(login) {
		return 403
	}
	if len(g.devices) >= 64 {
		return 429
	}
	return 200
}

func (g *gateway) issueInvitation(login [32]byte, invite *numberedInvite) (map[string]string, int) {
	if status := g.admission(login); status != 200 {
		return nil, status
	}
	claim, host := secret(), secret()
	now := time.Now().UTC()
	p := &pairing{created: now, id: uuid.NewString(), session: uuid.NewString(), claim: digest(claim), host: digest(host), hostLogin: login, invitation: invite, claimed: make(chan struct{}), done: make(chan struct{}), expiry: now.Add(loginWindow)}
	if invite != nil {
		if !now.Before(invite.until) {
			return nil, http.StatusGone
		}
		p.expiry = invite.until
	}
	g.devices[p.id] = p
	p.timer = time.AfterFunc(time.Until(p.expiry), func() { g.expire(p) })
	return map[string]string{"device": p.id, "session": p.session, "claim": claim, "token": host}, 200
}

type enrollment struct{ Device, Secret, Name string }

func readEnrollment(w http.ResponseWriter, r *http.Request) (enrollment, bool) {
	var b enrollment
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&b) != nil || len(b.Device) != 36 {
		w.WriteHeader(400)
		return b, false
	}
	return b, true
}
func (g *gateway) claim(w http.ResponseWriter, r *http.Request) {
	b, ok := readEnrollment(w, r)
	if !ok {
		return
	}
	g.mu.Lock()
	viewerLogin := digest(r.Header.Get("X-Spark-Session"))
	if !g.validLogin(viewerLogin) {
		g.mu.Unlock()
		fail(w, 403, "请先完成钉钉登录")
		return
	}
	p := g.devices[b.Device]
	if p == nil || !g.validPair(p) || !matches(p.claim, b.Secret) || !time.Now().Before(p.deadline()) {
		g.mu.Unlock()
		w.WriteHeader(410)
		return
	}
	if p.invitation != nil && g.login.policy.Enabled && !g.sameAccount(p.hostLogin, viewerLogin, time.Now()) {
		g.mu.Unlock()
		w.WriteHeader(http.StatusPreconditionRequired)
		return
	}
	reply := p.take(viewerLogin, "")
	g.mu.Unlock()
	respond(w, reply)
}

// Both pairing methods consume the very same invitation under gateway.mu.
// Once claimed, the peer key is immutable and published by closing claimed.
func (p *pairing) take(viewerLogin [32]byte, public string) map[string]string {
	token := secret()
	reply := map[string]string{"device": p.id, "session": p.session, "token": token}
	if inv := p.invitation; inv != nil {
		inv.password = [32]byte{}
		inv.viewerPublic = public
		reply["number"] = inv.number
		if public != "" {
			reply["public"] = inv.hostPublic
		}
	}
	p.claim = [32]byte{} // consume atomically: one link never grants two viewers
	p.viewer = digest(token)
	p.viewerLogin = viewerLogin
	now := time.Now()
	p.expiry = now.Add(8 * time.Hour)
	p.awaitingPeers(now)
	close(p.claimed)
	return reply
}

func (g *gateway) access(w http.ResponseWriter, r *http.Request, allowViewer bool) *pairing {
	b, ok := readEnrollment(w, r)
	if !ok {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	p := g.devices[b.Device]
	if p == nil || !g.validPair(p) || !(authorized(r, p.host) || allowViewer && authorized(r, p.viewer)) || !time.Now().Before(p.deadline()) {
		w.WriteHeader(401)
		return nil
	}
	// Only a host polling its own invitation can advertise that it is
	// waiting. A 24-hour number by itself is not evidence of availability.
	if !allowViewer && p.invitation != nil && p.viewer == [32]byte{} {
		p.invitation.lastPoll = time.Now()
		if validName(b.Name) {
			p.invitation.name = b.Name
		}
	}
	return p
}
func (g *gateway) wait(w http.ResponseWriter, r *http.Request) {
	p := g.access(w, r, false)
	if p == nil {
		return
	}
	select {
	case <-r.Context().Done():
	case <-p.done:
		w.WriteHeader(410)
	case <-p.claimed:
		reply := map[string]any{"ready": true}
		if p.invitation != nil && p.invitation.viewerPublic != "" {
			reply["public"] = p.invitation.viewerPublic
		}
		respond(w, reply)
	case <-time.After(10 * time.Second):
		w.WriteHeader(204)
	}
}
func (g *gateway) revoke(w http.ResponseWriter, r *http.Request) {
	p := g.access(w, r, true)
	if p == nil {
		return
	}
	g.mu.Lock()
	// Stop the room immediately. The host often sees its socket close
	// before this POST arrives, so leave only a short-lived exit reason
	// for the host's next dial. This receipt cannot open a connection.
	if g.devices[p.id] == p && p.joins > 0 && (p.invitation != nil || p.binding != "") &&
		authorized(r, p.viewer) && len(g.departures) < 256 {
		if g.departures == nil {
			g.departures = make(map[string][32]byte)
		}
		id := p.id
		g.departures[id] = p.host
		time.AfterFunc(30*time.Second, func() {
			g.mu.Lock()
			delete(g.departures, id)
			g.mu.Unlock()
		})
	}
	g.remove(p)
	g.mu.Unlock()
	w.WriteHeader(204)
}
func (g *gateway) expire(p *pairing) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !time.Now().Before(p.deadline()) {
		g.remove(p)
	}
}

// Called with g.mu. A timer belonging to a previous grant cannot close a new one.
func (g *gateway) remove(p *pairing) {
	if g.devices[p.id] != p {
		return
	}
	delete(g.devices, p.id)
	p.timer.Stop()
	close(p.done)
	if p.room != nil {
		g.detach(p, p.room)
	}
}
