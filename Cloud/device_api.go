package main

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"spark-sharkode/Session/devicepolicy"
	"spark-sharkode/internal/devicebook"
)

var deviceRoles = [...]string{"host", "viewer"}

type deviceProof struct{ ID, Token, Approval string }
type deviceInput struct {
	ID, Name, Token, Request, Role, Code string
	Hours                                int
	Proofs                               []deviceProof
}

func (a *console) devices(w http.ResponseWriter, r *http.Request) {
	g := a.owner
	d := &g.registry
	d.mu.Lock()
	g.mu.Lock()
	scope := g.scope()
	g.mu.Unlock()
	now := time.Now()
	items := make([]deviceView, 0, len(d.entries))
	for _, e := range d.entries {
		if e.Scope == scope {
			items = append(items, e.view(now))
		}
	}
	d.mu.Unlock()
	sort.Slice(items, func(i, j int) bool { return items[i].Created.After(items[j].Created) })
	respond(w, items)
}

func (g *gateway) deviceRoutes(mux *http.ServeMux) {
	if g.registry.root == "" {
		return
	}
	mux.HandleFunc("POST /v1/enroll/share", g.share)
	mux.HandleFunc("POST /v1/enroll/join", g.joinNumber)
	mux.HandleFunc("POST /v1/enroll/join-account", g.joinAccount)
	mux.HandleFunc("POST /v1/enroll/share-password", g.changePassword)
	mux.HandleFunc("POST /v1/enroll/approval-heartbeat", g.approvalHeartbeat)
	mux.HandleFunc("POST /v1/enroll/device-note", g.editDeviceNote)
	mux.HandleFunc("POST /v1/enroll/device-group", g.editDeviceGroup)
	for _, op := range []string{"bind", "presence", "request", "collect", "accept", "decline", "cancel", "unbind", "arm", "automatic", "disconnect", "device-code", "verified"} {
		mux.HandleFunc("POST /v1/enroll/"+op, func(w http.ResponseWriter, r *http.Request) {
			var in deviceInput
			if !readOne(http.MaxBytesReader(w, r.Body, 8192), &in) {
				w.WriteHeader(400)
				return
			}
			status, result := g.deviceOp(r, op, in)
			if status == http.StatusOK {
				respond(w, result)
				return
			}
			if status == http.StatusLocked && result == devicepolicy.DesktopLocked {
				w.Header().Set(devicepolicy.DesktopStateHeader, devicepolicy.DesktopLocked)
			}
			w.WriteHeader(status)
		})
	}
}

func (g *gateway) deviceOp(r *http.Request, op string, in deviceInput) (int, any) {
	d := &g.registry
	d.mu.Lock()
	defer d.mu.Unlock()
	login := digest(r.Header.Get("X-Spark-Session"))
	if op == "presence" {
		return g.presence(in.Proofs, login, r.Header.Get(devicepolicy.DesktopStateHeader),
			r.Header.Get(devicepolicy.ShareListHeader) == "1", r.Header.Get(devicebook.Header) == "1", r.Header.Get(devicebook.HistoryHeader))
	}
	g.mu.Lock()
	scope, valid := g.scope(), g.validLogin(login) && !g.draining
	g.mu.Unlock()
	if !valid {
		return 403, nil
	}
	now := time.Now()
	if !deviceID(in.ID) {
		return 400, nil
	}
	if op == "bind" {
		return g.bind(r, in, login, scope)
	}
	e := d.entries[in.ID]
	if e == nil || e.Scope != scope {
		return 410, nil
	}
	proof, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	side, valid := e.peerSide(proof)
	if !bearer || !valid {
		return 410, nil
	}
	e.markSeen(side, now)

	if op == "unbind" {
		if err := g.unbind(e); err != nil {
			return http.StatusInternalServerError, nil
		}
		return http.StatusNoContent, nil
	}
	caller := deviceCaller{
		side: side, login: login, scope: scope,
		policyAware: r.Header.Get("X-Spark-Policy") == "1",
		rolling:     r.Header.Get(devicepolicy.RollingApprovalHeader) == "1",
	}
	return g.deviceCall(r.Context(), op, in, caller, e, now)
}

// deviceOp holds the directory lock. Take one consistent snapshot of the
// login, policy and rooms instead of locking and hashing the scope twice.
func (g *gateway) presence(proofs []deviceProof, login [32]byte, state string, includeShares, includeBook bool, historyTag string) (int, any) {
	if len(proofs) > 16 {
		return 400, nil
	}
	g.mu.Lock()
	if !g.validLogin(login) || g.draining {
		g.mu.Unlock()
		return 403, nil
	}
	now := time.Now()
	// Distinguish a connected room from a device that is merely online.
	d := &g.registry
	var scope string
	active := make(map[string]bool, len(proofs))
	if len(proofs) != 0 || includeBook {
		scope = g.scope()
	}
	if len(proofs) != 0 {
		for _, proof := range proofs {
			active[proof.ID] = false
		}
		for _, p := range g.devices {
			if p.room == nil {
				continue
			}
			id := p.approvalDevice()
			if _, requested := active[id]; requested && g.connectedPair(p, now) {
				active[id] = true
			}
		}
	}
	rows := make([]deviceView, 0, len(proofs))
	for _, proof := range proofs {
		e := d.entries[proof.ID]
		if e == nil || e.Scope != scope {
			continue
		}
		side, ok := e.peerSide(proof.Token)
		if !ok {
			continue
		}
		if side == viewerSide && g.login.leases[login] != nil {
			e.viewerDevice = g.login.leases[login].device
		}
		e.markSeen(side, now)
		row := e.view(now)
		if side == viewerSide && row.HostOnline && !e.hostSince.IsZero() {
			row.OnlineSince = e.hostSince.Unix()
		}
		if number := d.numbers[e.HostIndex]; now.Before(number.Until) {
			row.Number = number.Number
		}
		if side == hostSide {
			// Only the bound host can report a lock. A rapid lock/unlock can
			// happen entirely between polls; invalidate pending calls either way.
			if state == devicepolicy.DesktopLocked || state == devicepolicy.DesktopResumed {
				if q := e.pending; q != nil && q.room == nil {
					e.pending = nil
					close(q.changed)
				}
			}
			current := now.Before(e.arm.until) && e.arm.login == login
			e.arm.locked = state == devicepolicy.DesktopLocked && current && e.arm.renewable &&
				(e.arm.present || e.arm.locked)
			e.arm.present = state != devicepolicy.DesktopLocked && current && matches(e.arm.proof, proof.Approval)
			if e.arm.present {
				row.TrustedUntil = e.arm.until.Unix()
			}
		}
		row.HostLocked = side == viewerSide && row.HostOnline && e.hostLocked(now)
		row.CanReturn = e.canReturn(now) && (side == hostSide || !g.login.policy.Enabled || g.sameAccount(e.arm.login, login, now))
		row.NeedsCode = e.codeRequired && !row.CanReturn && !row.HostLocked
		row.Connected = active[e.ID]
		row.Role = deviceRoles[side]
		if q := e.pending; side == hostSide && q != nil && q.room == nil && now.Before(q.expires) {
			row.Request = q.id
			row.Verified = q.verifiedBy != [32]byte{} && q.verifiedBy == login
		}
		rows = append(rows, row)
	}
	rows = mergeShares(rows, g.waitingShares(login, now, includeShares, rows))
	var me bookIdentity
	if includeBook {
		me = g.bookIdentity(login, scope)
	}
	g.mu.Unlock()
	if me.owner != "" {
		return d.withBook(me, rows, historyTag)
	}
	return 200, rows
}

// Snapshot only display metadata under gateway.mu. A bound peer may see that
// its host is sharing. New, unpaired hosts are private to the same account.
func (g *gateway) waitingShares(login [32]byte, now time.Time, include bool, rows []deviceView) map[string]deviceView {
	if !include || g.accessPolicy.BoundOnly || g.draining {
		return nil
	}
	// A cross-account share can only decorate a verified viewer binding.
	// Don't allocate a deviceView for every unrelated room on the relay.
	bound := make(map[string]bool)
	for _, row := range rows {
		if row.Role == "viewer" && row.Number != "" {
			bound[row.Number] = true
		}
	}
	mine := g.login.leases[login]
	if !g.login.policy.Enabled && len(bound) == 0 {
		return nil
	}
	waiting := make(map[string]deviceView)
	for _, p := range g.devices {
		inv := p.invitation
		if inv == nil {
			continue
		}
		if g.login.policy.Enabled {
			host := g.login.leases[p.hostLogin]
			if mine == nil || host == nil || mine.device == host.device ||
				(mine.account != host.account && !bound[inv.number]) {
				continue
			}
		}
		if !g.waitingShare(p, now) {
			continue
		}
		owner := g.sameAccount(p.hostLogin, login, now)
		if !owner && !bound[inv.number] {
			continue
		}
		row := deviceView{Number: inv.number, Sharing: true, HostOnline: true}
		row.AccountJoin = inv.accountShare && owner
		row.NeedsPassword = inv.accountShare && !owner
		if owner {
			row.Role = "share"
			row.Host = inv.name
			if row.Host == "" {
				row.Host = "电脑"
			}
			row.target = g.sharedTarget(p, row.Host)
		}
		waiting[inv.number] = row
	}
	return waiting
}

func mergeShares(rows []deviceView, waiting map[string]deviceView) []deviceView {
	if len(waiting) == 0 {
		return rows
	}
	// Prefer the most recent binding. A disabled or locked binding must
	// never reappear as a separate selectable unpaired computer.
	for i := len(rows) - 1; i >= 0 && len(waiting) > 0; i-- {
		row := &rows[i]
		share, ok := waiting[row.Number]
		if !ok || row.Role != "viewer" {
			continue
		}
		delete(waiting, row.Number)
		if row.Rights.Enabled && !row.HostLocked && !row.Connected {
			row.Sharing, row.HostOnline = true, true
			row.AccountJoin, row.NeedsPassword = share.AccountJoin, share.NeedsPassword
			if row.AccountJoin || row.NeedsPassword {
				row.NeedsCode = false
				row.CanReturn = row.CanReturn && row.AccountJoin
			}
		}
	}
	first := len(rows)
	for _, share := range waiting {
		if share.Role == "share" {
			rows = append(rows, share)
		}
	}
	fresh := rows[first:]
	if len(fresh) > 1 {
		sort.Slice(fresh, func(i, j int) bool { return fresh[i].Number < fresh[j].Number })
	}
	return rows
}
