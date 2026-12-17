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
)

// The HTTPS token authorizes only one role on one device. The independent
// media key in the invitation fragment never passes through this service.
type pairing struct {
	created                time.Time
	toViewer, toHost       atomic.Uint64
	id, session            string
	claim, host, viewer    [32]byte
	hostLogin, viewerLogin [32]byte
	claimed, done          chan struct{}
	timer                  *time.Timer
	expiry                 time.Time
	room                   *liveRoom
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
	if !authorized(r, g.owner) {
		w.WriteHeader(401)
		return
	}
	claim, host := secret(), secret()
	p := &pairing{created: time.Now().UTC(), id: uuid.NewString(), session: uuid.NewString(), claim: digest(claim), host: digest(host), claimed: make(chan struct{}), done: make(chan struct{}), expiry: time.Now().Add(5 * time.Minute)}
	g.mu.Lock()
	p.hostLogin = digest(r.Header.Get("X-Spark-Session"))
	if !g.validLogin(p.hostLogin) {
		g.mu.Unlock()
		fail(w, 403, "请先完成钉钉登录")
		return
	}
	if len(g.devices) >= 64 {
		g.mu.Unlock()
		w.WriteHeader(429)
		return
	}
	g.devices[p.id] = p
	p.timer = time.AfterFunc(time.Until(p.expiry), func() { g.expire(p) })
	g.mu.Unlock()
	respond(w, map[string]string{"device": p.id, "session": p.session, "claim": claim, "token": host})
}

type enrollment struct{ Device, Secret string }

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
	if p == nil || !g.validPair(p) || !matches(p.claim, b.Secret) || !time.Now().Before(p.expiry) {
		g.mu.Unlock()
		w.WriteHeader(410)
		return
	}
	token := secret()
	p.claim = [32]byte{} // consume atomically: one link never grants two viewers
	p.viewer = digest(token)
	p.viewerLogin = viewerLogin
	p.expiry = time.Now().Add(8 * time.Hour)
	p.timer.Reset(time.Until(p.expiry))
	close(p.claimed)
	g.mu.Unlock()
	respond(w, map[string]string{"device": p.id, "session": p.session, "token": token})
}

func (g *gateway) access(w http.ResponseWriter, r *http.Request, allowViewer bool) *pairing {
	b, ok := readEnrollment(w, r)
	if !ok {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	p := g.devices[b.Device]
	if p == nil || !g.validPair(p) || !(authorized(r, p.host) || allowViewer && authorized(r, p.viewer)) || !time.Now().Before(p.expiry) {
		w.WriteHeader(401)
		return nil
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
		respond(w, map[string]bool{"ready": true})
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
	g.remove(p)
	g.mu.Unlock()
	w.WriteHeader(204)
}
func (g *gateway) expire(p *pairing) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !time.Now().Before(p.expiry) {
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
