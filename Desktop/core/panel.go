package desktop

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/skip2/go-qrcode"
	"spark-sharkode/Session"
)

// The only control-plane caller is the in-process Tauri bridge.
type panel struct {
	downloads string
	pinned    bool
	prepare   func(bool) error
	account   *session.Account

	openDingTalk func(string) error
	openBrowser  func(string) error

	copyInvite  func(string) bool
	update      updater
	mu          sync.Mutex
	desktop     desktop
	status      string
	generation  int
	bar         hostBarState
	notifyBar   func()
	opening     bool
	stopping    bool
	viewers     int
	codec       encoderBridge
	binding     string
	trusted     bool
	clip        clipHub
	side        sideChannel
	audio       audioHub
	virtual     virtualService
	accessMu    sync.Mutex
	interactive func() error
	plan        *hostPlan // set only by a local start, cleared by stop
	link        *session.Link
	cancel      context.CancelFunc
	done        chan struct{}
	qr          string
}

// Only a confirmed lock of the current local session is temporary. Unknown
// desktops, a user switch and explicit stops still revoke the local window.
var errDesktopLocked = errors.New("桌面已锁定")

// Check before opening a share and after the network request.
// Continue checking while a tab is paused: there may be no capture calls.
func (p *panel) desktopReady() bool {
	if p.interactive == nil {
		return true
	}
	p.accessMu.Lock()
	defer p.accessMu.Unlock()
	if err := p.interactive(); err != nil {
		p.endHosting(nil, err)
		return false
	}
	p.account.SetDesktopLocked(false)
	p.mu.Lock()
	l := p.link
	p.mu.Unlock()
	if l != nil {
		l.ResumeAfterUnlock()
	}
	return true
}

func (p *panel) watchDesktop(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			p.desktopReady()
		}
	}
}

func (p *panel) stop() { p.stopWhen(nil) }

// A click queued by a previous panel must not end a subsequent connection.
func (p *panel) stopSharing(shown *hostBarState) {
	p.stopWhen(func() bool {
		return shown.mode != hostInactive && shown.since == p.bar.since && shown.generation == p.generation
	})
}

func (p *panel) stopWhen(matches func() bool) { p.endHosting(matches, nil) }

// Only an existing, authorized and pause-aware peer may keep a transport.
// Pending invitations, user switches and explicit stops still end the link.
func (p *panel) endHosting(matches func() bool, cause error) {
	p.mu.Lock()
	if matches != nil && !matches() {
		p.mu.Unlock()
		return
	}
	if p.account != nil {
		if cause == errDesktopLocked {
			p.account.SetDesktopLocked(true)
			if p.link != nil && p.bar.mode != hostInactive && p.link.PauseForLock() {
				p.qr = ""
				p.status = "电脑已锁屏，已暂停共享"
				p.setBarLocked(hostConnected)
				p.mu.Unlock()
				return
			}
		} else {
			p.account.ClearApprovals()
		}
	}
	if cause != nil && p.link == nil && !p.opening {
		p.mu.Unlock()
		return
	}
	p.generation++
	p.setBarLocked(hostInactive)
	p.opening = false
	p.trusted = false
	p.binding = ""
	if p.cancel != nil {
		p.cancel()
	}
	if p.link != nil {
		p.link.Close()
	}
	done := p.done
	if done != nil {
		p.stopping = true
	}
	p.cancel, p.link, p.done, p.plan = nil, nil, nil, nil
	p.qr, p.status = "", "已停止共享"
	if cause == errDesktopLocked {
		p.status = "本次共享已因锁屏结束"
	}
	p.mu.Unlock()
	if done != nil {
		<-done
		p.mu.Lock()
		p.stopping = false
		p.mu.Unlock()
	}
}

func (p *panel) open(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Server, Password, Activation, BindName, HostName string
		Options                                          shareOptions
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil {
		w.WriteHeader(400)
		return
	}
	p.openHost(w, r, hostPlan{server: input.Server, name: input.BindName, hostName: input.HostName, options: input.Options}, func() (*session.Link, error) {
		return p.account.OpenNamedShare(input.Server, input.Password, input.Activation, input.HostName)
	})
}

// Match the invitation, not the reusable device number: a delayed click must
// never change a password for a subsequent sharing session.
func (p *panel) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct{ Invitation, Password string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&in) != nil {
		w.WriteHeader(400)
		return
	}
	p.mu.Lock()
	link := p.link
	ready := link != nil && p.qr != "" && in.Invitation == link.PairingID()
	p.mu.Unlock()
	if !ready || !p.desktopReady() {
		writeUpdate(w, 409, object{"error": "本次配对已结束"})
		return
	}
	if err := link.ChangePassword(in.Password); err != nil {
		writeUpdate(w, 400, object{"error": err.Error()})
		return
	}
	w.WriteHeader(204)
}

// Call with mu held. Several viewers may coexist; hosting or installing is exclusive.
func (p *panel) exclusive() bool {
	return p.link != nil || p.opening || p.stopping || p.update.busy || p.update.installed != ""
}

func (p *panel) busy() bool {
	return p.exclusive() || p.viewers != 0
}

type hostPlan struct {
	server, name, hostName string
	options                shareOptions
	trusted                bool
}

// Called under mu. A bound device may replace a waiting code but never an
// active connection, a system source picker or a stopping share.
func (p *panel) waitingShare() bool {
	return p.plan != nil && !p.opening && p.link != nil && p.qr != "" && p.link.Invite() != ""
}

func (p *panel) openHost(w http.ResponseWriter, r *http.Request, plan hostPlan, open func() (*session.Link, error)) {
	if !p.desktopReady() {
		writeUpdate(w, http.StatusConflict, object{"error": "请在已解锁的本机桌面上开启共享。"})
		return
	}
	p.mu.Lock()
	standby := p.link
	if p.busy() && !(plan.server == "" && p.waitingShare()) {
		p.mu.Unlock()
		w.WriteHeader(409)
		return
	}
	if standby == nil {
		p.generation++
		p.status = "正在连接中转服务器…"
	}
	id := p.generation
	p.opening = true
	p.mu.Unlock()
	// Native permission sheets can outlive the window. Keep stop and
	// status responsive and recheck ownership before starting the link.
	if p.prepare != nil {
		err := p.prepare(plan.trusted)
		p.mu.Lock()
		cancelled := p.generation != id || r.Context().Err() != nil
		if p.generation == id && (cancelled || err != nil) {
			p.opening = false
			if standby == nil {
				p.status = "尚未共享"
			}
		}
		p.mu.Unlock()
		if err != nil {
			writeUpdate(w, http.StatusConflict, object{"error": err.Error()})
			return
		}
		if cancelled {
			w.WriteHeader(http.StatusConflict)
			return
		}
	}
	link, err := open()
	if !p.desktopReady() {
		if link != nil {
			link.Close()
		}
		w.WriteHeader(http.StatusConflict)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.generation != id || r.Context().Err() != nil {
		if link != nil {
			link.Close()
		}
		if p.generation == id {
			p.opening = false
			if standby == nil {
				p.status = "操作已取消"
			}
		}
		return
	}
	p.opening = false
	if err != nil {
		if standby == nil {
			p.status = "尚未共享"
		}
		info := object{"error": err.Error()}
		switch err {
		case session.ErrActivationRequired:
			info["activation"] = "code"
		case session.ErrOwnerSetup:
			info["activation"] = "owner"
		}
		writeUpdate(w, http.StatusBadRequest, info)
		return
	}
	var previous chan struct{}
	if standby != nil {
		if p.link != standby || !p.waitingShare() {
			link.Close()
			w.WriteHeader(409)
			return
		}
		if plan.trusted {
			// Verifying a bound caller must not enable permissions that
			// the host turned off on the current share.
			plan.options.Files = p.plan.options.Files
			plan.options.Reconnect = plan.options.Reconnect && p.plan.options.Reconnect
		}
		previous = p.done
		p.cancel()
		standby.Close()
		p.generation++
		id = p.generation
	} else if plan.server != "" {
		initial := plan
		p.plan = &initial
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	p.link, p.cancel, p.done = link, cancel, done
	p.qr, p.binding = "", ""
	p.trusted = plan.trusted
	if plan.trusted {
		plan.options.Virtual = link.ReconnectDisplay()
	}
	p.status = "等待设备连接"
	if link.Invite() != "" {
		p.status = "正在准备共享…"
	}
	go func() {
		defer close(done)
		defer cancel()
		defer func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.generation == id {
				p.setBarLocked(hostInactive)
				p.link, p.cancel, p.done, p.plan = nil, nil, nil, nil
				p.qr = ""
				p.trusted = false
			}
		}()
		if previous != nil {
			<-previous
		}
		p.runShare(ctx, id, plan, link)
	}()
	w.WriteHeader(204)
}

// The local switch, not a viewer, owns the lifetime of a numbered share.
// Never reuse a room, capture source, cryptographic key or transfer channel.
func (p *panel) runShare(ctx context.Context, id int, plan hostPlan, link *session.Link) {
	defer func() { link.Close() }()
	for ctx.Err() == nil {
		if invite := link.Invite(); invite != "" {
			if err := p.publishInvitation(ctx, id, link, invite); err != nil {
				p.hostStatus(id, hostInactive, err.Error())
				return
			}
		}
		host := &host{desktop: p.desktop, codec: &p.codec, bind: p.bindOnce(plan.name, plan.options), options: plan.options, clip: &p.clip, side: &p.side, audio: &p.audio, virtual: p.virtual}
		host.run(ctx, link, func(mode hostMode, message string) {
			p.hostStatus(id, mode, message)
		})
		p.mu.Lock()
		if ctx.Err() != nil || p.generation != id || p.plan == nil || !link.Reoffer() {
			p.mu.Unlock()
			return
		}
		plan = *p.plan
		p.qr, p.binding, p.trusted = "", "", false
		p.setBarLocked(hostInactive)
		p.status = "正在准备共享…"
		p.mu.Unlock()
		link.Close()
		if p.interactive != nil && p.interactive() != nil {
			p.hostStatus(id, hostInactive, "已停止共享")
			return
		}
		next, err := p.account.OpenNamedShare(plan.server, "", "", plan.hostName)
		if err != nil {
			p.hostStatus(id, hostInactive, err.Error())
			return
		}
		link = next
		if p.interactive != nil && p.interactive() != nil {
			p.hostStatus(id, hostInactive, "已停止共享")
			return
		}
		p.mu.Lock()
		if ctx.Err() != nil || p.generation != id {
			p.mu.Unlock()
			return
		}
		p.link = link
		p.mu.Unlock()
	}
}

// Android requests the first frame as soon as it pairs. On Ubuntu, let the
// owner choose the permitted source before making the invitation available.
// No capture, input, binding or reuse across peers during this wait.
func (p *panel) publishInvitation(ctx context.Context, id int, link *session.Link, invite string) error {
	img, err := qrcode.Encode(invite, qrcode.Medium, 260)
	if err != nil {
		return err
	}
	if d, ok := p.desktop.(interface {
		prepareInvitation(context.Context, *session.Link) error
	}); ok {
		p.hostStatus(id, hostInactive, "请在系统窗口选择要共享的屏幕")
		if err := d.prepareInvitation(ctx, link); err != nil {
			return err
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.generation == id && ctx.Err() == nil {
		p.qr = "data:image/png;base64," + base64.StdEncoding.EncodeToString(img)
		p.status = "等待配对"
	}
	return nil
}

// Only the three high-rate binary channels listen on loopback. Never serve
// the UI or the account / device / update / sharing APIs over the network.
func (p *panel) streams(addr, route, origin string) http.Handler {
	mux := http.NewServeMux()
	p.viewerRoutes(mux, origin, route)
	p.encoderRoutes(mux, origin, route)
	p.sideRoutes(mux, origin, route)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != addr || r.Header.Get("Origin") != origin {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (p *panel) commands() http.Handler {
	const route = "/"
	mux := http.NewServeMux()
	p.accountRoutes(mux, route)
	p.deviceRoutes(mux, route)
	mux.HandleFunc("GET "+route+"virtual", p.signedIn(func(w http.ResponseWriter, r *http.Request) {
		if p.virtual == nil {
			writeUpdate(w, 200, []virtualTarget{})
			return
		}
		rows, err := p.virtual.targets()
		if err != nil {
			writeUpdate(w, 409, object{"error": err.Error()})
			return
		}
		writeUpdate(w, 200, rows)
	}))
	mux.HandleFunc("GET "+route+"status", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		state := p.accountState("status", "")
		invite, seconds := "", 0
		if state.Phase == "ready" && p.link != nil && p.qr != "" {
			invite, seconds = p.link.Invite(), p.link.InviteSeconds()
		}
		if seconds == 0 {
			invite, p.qr = "", ""
		}
		var download object
		if task, offer := p.update.transfer, p.update.offer; task != nil && offer != nil {
			download = object{
				"attempt": p.update.attempt, "signature": offer.Signature,
				"received": task.Received(), "size": offer.Size, "installing": p.update.installing,
			}
		}
		status := object{
			"indicator": p.bar.title(false), "elapsed": p.bar.elapsed(time.Now()),
			"download": download, "viewers": p.viewers, "binding": p.binding, "trusted": p.trusted, "clipboard": p.clip.enabled(p.link), "side": p.side.current(p.link), "sound": p.audio.allowed(p.link), "playing": p.audio.playing(p.link),
			"account": state, "active": p.opening || p.link != nil, "status": p.status,
			"link": invite, "seconds": seconds, "qr": p.qr, "installed": p.update.installed,
		}
		if invite != "" {
			status["number"], status["password"] = p.link.DeviceNumber(), p.link.ConnectionPassword()
			status["invitation"] = p.link.PairingID()
		}
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(status)
	})
	mux.HandleFunc("GET "+route+"updates", p.signedIn(p.updateConfig))
	mux.HandleFunc("POST "+route+"updates/auto", p.signedIn(p.saveAutoCheck))
	mux.HandleFunc("POST "+route+"updates/check", p.signedIn(p.checkUpdate))
	mux.HandleFunc("POST "+route+"updates/install", p.signedIn(p.installUpdate))
	mux.HandleFunc("POST "+route+"updates/cancel", p.signedIn(p.cancelUpdate))
	mux.HandleFunc("POST "+route+"sound-stop", p.signedIn(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		l := p.link
		if p.plan != nil {
			p.plan.options.Sound = false
		}
		p.mu.Unlock()
		if l != nil {
			p.audio.detach(l)
			_ = sendAux(l, object{"type": "sound", "enabled": false, "revoked": true})
		}
		w.WriteHeader(204)
	}))
	mux.HandleFunc("POST "+route+"clip-stop", p.signedIn(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		l := p.link
		if p.plan != nil {
			p.plan.options.Clipboard = false
		}
		p.mu.Unlock()
		if l != nil {
			p.clip.disable(l)
			_ = sendAux(l, object{"type": "clipState", "enabled": false, "revoked": true})
		}
		w.WriteHeader(204)
	}))
	// Only a local button may copy the current invitation. Never accept
	// arbitrary clipboard data or forward a pairing link via text sync.
	mux.HandleFunc("POST "+route+"copy-invite", p.signedIn(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		link := p.link
		ready := p.qr != ""
		p.mu.Unlock()
		if ready && link != nil && p.copyInvite != nil && p.desktopReady() {
			if invite := link.Invite(); invite != "" && p.copyInvite(invite) {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		w.WriteHeader(http.StatusConflict)
	}))
	mux.HandleFunc("POST "+route+"start", p.signedIn(p.open))
	mux.HandleFunc("POST "+route+"share-password", p.signedIn(p.changePassword))
	mux.HandleFunc("POST "+route+"stop", func(w http.ResponseWriter, r *http.Request) { p.stop(); w.WriteHeader(204) })
	return mux
}
