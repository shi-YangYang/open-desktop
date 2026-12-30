package session

import (
	"context"
	"crypto/ecdh"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

type Event struct {
	Kind, Body string
	Data       []byte
}

type invitation struct {
	value, password, name string
	deadline              time.Time
	refreshAfter          time.Time
	remember              func(string) error
	private               *ecdh.PrivateKey
}

type Link struct {
	renewal      atomic.Pointer[approvalRenewal]
	renewalReady chan struct{}
	client       *http.Client
	dialer       *websocket.Dialer
	ctx          context.Context
	cancel       context.CancelFunc
	once         sync.Once
	passwordMu   sync.Mutex
	reoffer      atomic.Bool
	endpoint     string
	invite       atomic.Pointer[invitation]
	grant        grant
	key          [32]byte
	host         bool
	events       chan *Event
	desktopMu    sync.Mutex // serialize local lock notifications with transport teardown
	active       atomic.Pointer[connection]
}

type connection struct {
	*wire
	owner               *Link
	extended            atomic.Bool
	stats               telemetry
	lockAware           atomic.Bool
	held                atomic.Bool
	parked              atomic.Bool
	restoring, checking bool // host only, under owner.desktopMu
	presenceAttempts    int  // per hold, under owner.desktopMu
	ctx                 context.Context
	cancel              context.CancelFunc
	flow                window
	frameMu             sync.Mutex
	lastSample          float64
	paused              bool // under frameMu; late frames must not restart a paused picture
	lastPicture         atomic.Pointer[time.Time]
}

func start(endpoint string, g grant, key [32]byte, invite string) *Link {
	var offer *invitation
	if invite != "" {
		offer = &invitation{value: invite}
	}
	return startRole(endpoint, g, key, offer, offer != nil, nil, nil)
}

func startRole(endpoint string, g grant, key [32]byte, invite *invitation, host bool, renewal *approvalRenewal, joined func(time.Time)) *Link {
	ctx, cancel := context.WithCancel(context.Background())
	l := &Link{client: sessionClient(), dialer: websocket.DefaultDialer, ctx: ctx, cancel: cancel, endpoint: endpoint, grant: g, key: key, host: host, events: make(chan *Event, 8)}
	if host {
		l.renewalReady = make(chan struct{})
		if renewal != nil {
			l.renewal.Store(renewal)
			close(l.renewalReady)
		}
	}
	if invite != nil {
		if invite.deadline.IsZero() {
			invite.deadline = time.Now().Add(connectWindow)
		}
		l.invite.Store(invite)
	}
	go l.run(joined)
	return l
}

// pendingInvite stops exposing a single-use link as soon as the claim
// completes, even if the peer is still negotiating the connection.
func (l *Link) pendingInvite() (string, int) {
	if p := l.invite.Load(); p != nil && l.ctx.Err() == nil {
		if left := time.Until(p.deadline); left > 0 {
			return p.value, int((left + time.Second - 1) / time.Second)
		}
	}
	return "", 0
}

func (l *Link) Invite() string {
	value, _ := l.pendingInvite()
	return value
}

// Keep the public bridge compatible with gomobile's single-value ABI.
func (l *Link) InviteSeconds() int {
	_, seconds := l.pendingInvite()
	return seconds
}

func (l *Link) Next() *Event {
	select {
	case <-l.ctx.Done():
		return nil
	case e := <-l.events:
		if l.ctx.Err() != nil {
			return nil
		}
		return e
	}
}

func (l *Link) Close() {
	l.once.Do(func() {
		l.cancel()
		if c := l.active.Load(); c != nil {
			c.stop()
		}
		// An explicit disconnect ends the grant on either side. A transient
		// socket failure, in contrast, leaves it available for reconnect.
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = l.post(ctx, "stop", map[string]string{"device": l.grant.Device}, nil)
		}()
	})
}
func (l *Link) emit(e *Event) {
	select {
	case <-l.ctx.Done():
	case l.events <- e:
	}
}

// A lost network cannot keep an expired pairing in the UI forever. The
// relay can end an attempt earlier; retries never renew this local budget.
const connectWindow = 5 * time.Minute

// Reoffer is true only on an ordinary viewer departure or an idle code
// rotation. A local stop, account expiry or administrator cancellation wins.
func (l *Link) Reoffer() bool { return l.ctx.Err() == nil && l.reoffer.Load() }

func (l *Link) run(joined func(time.Time)) {
	defer close(l.events)
	defer l.invite.Store(nil)
	wait, offline := l.invite.Load() != nil, false
	connected := false
	var usage sessionUsage
	backoff := time.Second
	limit := time.Now().Add(connectWindow)
	if p := l.invite.Load(); p != nil {
		limit = p.deadline
	}
	for l.ctx.Err() == nil {
		var err error
		if wait {
			ctx, cancel := context.WithDeadline(l.ctx, limit)
			err = l.waitForViewer(ctx)
			cancel()
			if err == nil {
				l.invite.Store(nil)
				wait = false
				limit = time.Now().Add(connectWindow)
			}
		}
		if err == nil {
			ctx, cancel := context.WithDeadline(l.ctx, limit)
			w, dialErr := l.dial(ctx)
			cancel()
			err = dialErr
			if err == nil {
				live, stop := context.WithCancel(l.ctx)
				c := &connection{wire: w, owner: l, ctx: live, cancel: stop}
				if !connected {
					usage.started = time.Now()
				}
				c.stats.usage = usage
				c.flow.reset()
				l.active.Store(c)
				if l.ctx.Err() != nil {
					c.stop()
					l.active.Store(nil)
					return
				}
				offline = false
				connected = true
				if joined != nil {
					go joined(time.Now())
					joined = nil
				}
				l.emit(&Event{Kind: "connected"})
				started := time.Now()
				err = c.serve()
				usage = c.stats.finish()
				l.desktopMu.Lock()
				l.active.Store(nil)
				l.desktopMu.Unlock()
				// Only this live authenticated channel may wait for the OS.
				// Never replace it with a newly dialled socket during a lock.
				if c.held.Load() {
					err = expired
				}
				limit = time.Now().Add(connectWindow)
				if time.Since(started) > 10*time.Second {
					backoff = time.Second
				}
			}
		}
		if l.ctx.Err() != nil {
			return
		}
		if wait && !time.Now().Before(limit) {
			if offer := l.invite.Load(); offer != nil && !offer.refreshAfter.IsZero() {
				// Relay TTL was measured between sending and receiving the reply.
				// Hide credentials at the early bound, refresh at the late one.
				select {
				case <-l.ctx.Done():
					return
				case <-time.After(time.Until(offer.refreshAfter)):
					l.reoffer.Store(true)
				}
			}
		}
		if errors.Is(err, expired) || errors.Is(err, badPacket) || errors.Is(err, loginRequired) {
			message := err.Error()
			if connected && errors.Is(err, expired) {
				message = "远程连接已结束"
			}
			l.emit(&Event{Kind: "ended", Body: message})
			return
		}
		remaining := time.Until(limit)
		if remaining <= 0 {
			message := "重连超时，请重新配对"
			if wait {
				message = expired.Error()
			}
			l.emit(&Event{Kind: "ended", Body: message})
			return
		}
		if !offline {
			offline = true
			l.emit(&Event{Kind: "offline", Body: "连接中断，正在重连…"})
		}
		select {
		case <-l.ctx.Done():
			return
		case <-time.After(min(backoff, remaining)):
		}
		backoff = min(8*time.Second, backoff*2)
	}
}
func (c *connection) stop() {
	c.cancel()
	c.conn.Close()
}
func (c *connection) deliver(e *Event) error {
	select {
	case <-c.ctx.Done():
		return c.ctx.Err()
	case c.owner.events <- e:
		return nil
	case <-time.After(3 * time.Second):
		return errors.New("端侧处理超时")
	}
}
func (c *connection) serve() error {
	var wg sync.WaitGroup
	defer func() { c.stop(); wg.Wait() }()
	wg.Go(c.watch)
	// dial has verified the remote device. Each real reconnect starts a
	// fresh heartbeat; a failed handshake never reaches this point.
	if c.owner.host {
		wg.Go(func() {
			// First-time pairing can finish after the devices are connected.
			select {
			case <-c.ctx.Done():
			case <-c.owner.renewalReady:
				c.owner.renewal.Load().watch(c)
			}
		})
	}
	for {
		e, err := c.receive()
		if err != nil {
			return err
		}
		if e.Kind == "ping" {
			continue
		}
		if err = c.handle(e); err != nil {
			return err
		}
	}
}
func (c *connection) watch() {
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	ping := time.Now()
	lastStats := ping
	var lastRefresh time.Time
	for {
		select {
		case <-c.ctx.Done():
			return
		case now := <-tick.C:
			if c.held.Load() {
				lastStats = now
			}
			if !c.owner.host && c.stats.ready.Load() && now.Sub(lastStats) >= time.Second {
				c.publishStats(now, now.Sub(lastStats))
				lastStats = now
			}
			// A healthy socket or a stream of input receipts is not proof that
			// video is still arriving. Recover only after a target was selected.
			if last := c.lastPicture.Load(); last != nil && !c.held.Load() && now.Sub(*last) > 4*time.Second {
				if now.Sub(*last) > 9*time.Second {
					c.stop()
					return
				}
				if now.Sub(lastRefresh) >= 2*time.Second {
					lastRefresh = now
					if c.send("refresh", "", nil) != nil {
						c.stop()
						return
					}
				}
			}
			c.flow.Lock()
			age := c.flow.age(now)
			c.flow.Unlock()
			if age > 5*time.Second {
				c.stop()
				return
			}
			if now.Sub(ping) >= 4*time.Second {
				if err := c.send("ping", "", nil); err != nil {
					c.stop()
					return
				}
				ping = now
			}
		}
	}
}

func (c *connection) handle(e *Event) error {
	if handled, err := c.handleDesktopState(e); handled {
		return err
	}
	if !c.owner.permitted(e.Kind, e.Body) {
		// An out-of-policy message from a peer has no effect on the host.
		return nil
	}
	// A list request with a capability marker is safe on legacy hosts, which
	// ignore its body. Never send an extension packet to an old viewer.
	if c.owner.host && e.Kind == "list" && e.Body == DesktopExtensions {
		c.extended.Store(true)
	}
	if e.Kind == "probe" || e.Kind == "echo" {
		if !c.extended.Load() || len(e.Body) > 24 || len(e.Body) == 0 {
			return badPacket
		}
		if c.owner.host && e.Kind == "probe" {
			return c.send("echo", e.Body, nil)
		}
		if !c.owner.host && e.Kind == "echo" {
			c.stats.observe(e.Body, time.Now())
			return nil
		}
		return badPacket
	}
	if e.Kind == "aux" {
		if !c.extended.Load() || len(e.Body) > maxBody || len(e.Data) > 0 {
			return badPacket
		}
		if !c.owner.host {
			var m struct {
				Type        string
				PauseOnLock bool
			}
			if !c.stats.ready.Load() && json.Unmarshal([]byte(e.Body), &m) == nil && m.Type == "hello" {
				c.stats.ready.Store(true)
				if m.PauseOnLock && c.lockAware.CompareAndSwap(false, true) {
					if err := c.send("lockAware", "", nil); err != nil {
						return err
					}
				}
			}
			c.stats.received.Add(uint64(len(e.Body)))
		}
		return c.deliver(e)
	}
	if c.owner.host {
		switch e.Kind {
		case "seen":
			c.flow.seen(e.Body, time.Now())
			return nil
		case "refresh", "select":
			// A decoder reset abandons the entire previous dependency chain.
			// Waiting for an ACK for that chain would deadlock a full window.
			if e.Kind == "select" {
				c.flow.suspend(false)
				return c.deliver(e)
			}
			c.flow.refresh()
			return nil
		case "suspend":
			if !c.extended.Load() {
				return badPacket
			}
			c.flow.suspend(true)
			return c.deliver(e)
		case "list", "action":
			return c.deliver(e)
		}
	} else {
		switch e.Kind {
		case "problem":
			c.frameMu.Lock()
			c.paused = true
			c.lastPicture.Store(nil)
			c.frameMu.Unlock()
			return c.deliver(e)
		case "targets", "receipt":
			// Legacy Windows hosts serialized an empty slice as JSON null.
			// Normalize it before the strict Swift and Android decoders.
			if e.Kind == "targets" && e.Body == "null" {
				e.Body = "[]"
			}
			return c.deliver(e)
		case "frame":
			return c.receiveFrame(e)
		}
	}
	return badPacket
}

const DesktopExtensions = "spark-desktop/2"

func (l *Link) Send(kind, body string, data []byte) error {
	c := l.active.Load()
	if c == nil || c.ctx.Err() != nil {
		return errors.New("连接已断开")
	}
	// Only transport keepalives and the internal state exchange are allowed
	// while parked. Drop stale UI, capture and file work; never queue it.
	if c.held.Load() {
		return nil
	}
	if len(body) > maxBody || len(data) > maxVideo {
		return badPacket
	}
	if !l.permitted(kind, body) {
		return errRestricted
	}
	if l.host && kind == "frame" {
		return c.publish(body, data)
	}
	if len(data) > 0 {
		return badPacket
	}
	if !l.host && kind == "shown" {
		kind = "seen"
		c.stats.drawn.Add(1)
	}
	if !l.host && kind == "list" && body == DesktopExtensions {
		c.extended.Store(true)
	}
	if kind == "aux" {
		if !c.extended.Load() {
			return badPacket
		}
	} else if l.host {
		switch kind {
		case "targets", "receipt":
		case "problem":
			// A discarded source has no more ACKs. Release the old frame
			// budget before the viewer waits for a new choice.
			c.flow.refresh()
		default:
			return badPacket
		}
	} else {
		switch kind {
		case "select":
			c.frameMu.Lock()
			if c.held.Load() {
				c.frameMu.Unlock()
				return nil
			}
			c.paused = false
			now := time.Now()
			c.lastPicture.Store(&now)
			c.frameMu.Unlock()
		case "suspend":
			if !c.extended.Load() || !c.stats.ready.Load() {
				return badPacket
			}
			c.frameMu.Lock()
			c.paused = true
			c.lastPicture.Store(nil)
			c.frameMu.Unlock()
		case "list", "refresh", "seen", "action":
		default:
			return badPacket
		}
	}
	if err := c.send(kind, body, nil); err != nil {
		c.stop()
		return err
	}
	return nil
}

func (c *connection) publish(body string, data []byte) error {
	f, err := parsePicture(body, data)
	if err != nil {
		return err
	}
	size := len(body) + len(data)
	if f.Codec == "avc" {
		if !c.flow.reserveAVC(c.ctx, f.ID, size, f.key()) {
			return nil
		}
	} else if !c.flow.reserve(f.ID, size, true, time.Now()) {
		return nil
	}
	if err = c.send("frame", body, data); err != nil {
		c.stop()
	}
	return err
}

func (l *Link) Bitrate() int {
	c := l.active.Load()
	if c == nil {
		return 0
	}
	c.flow.Lock()
	defer c.flow.Unlock()
	return c.flow.rate
}
func (l *Link) WantsFrame() bool { return l.WaitForFrame(0) }

// WaitForFrame wakes on the ACK that frees a capture slot. Never hold the
// encoder, input channel or a mutex during the wait. Keep the bridge argument
// in milliseconds for mobile callers. A selection change cancels it.
func (l *Link) WaitForFrame(milliseconds int) bool {
	c := l.active.Load()
	if c == nil {
		return false
	}
	w := &c.flow
	w.Lock()
	defer w.Unlock()
	epoch := w.epoch
	deadline := time.Now().Add(time.Duration(min(milliseconds, 50)) * time.Millisecond)
	for !w.suspended && epoch == w.epoch && c.ctx.Err() == nil {
		if !w.blocked(time.Now(), 0) {
			return true
		}
		if milliseconds <= 0 || !time.Now().Before(deadline) {
			return false
		}
		wake := w.waitLocked()
		w.Unlock()
		select {
		case <-wake:
		case <-c.ctx.Done():
		case <-time.After(time.Until(deadline)):
		}
		w.Lock()
	}
	return false
}
func (l *Link) NeedsKeyframe() bool {
	c := l.active.Load()
	if c == nil {
		return false
	}
	c.flow.Lock()
	defer c.flow.Unlock()
	return c.flow.keyNeeded
}

type picture struct {
	ID    string   `json:"id"`
	Codec string   `json:"codec"`
	Stamp float64  `json:"sampledAt"`
	Sets  [][]byte `json:"avcParameterSets"`
}

func parsePicture(body string, data []byte) (picture, error) {
	var f picture
	if len(body) > 16384 || len(data) == 0 || json.Unmarshal([]byte(body), &f) != nil || len(f.ID) != 36 || f.Stamp <= 0 {
		return f, badPacket
	}
	switch f.Codec {
	case "jpeg":
		if len(f.Sets) != 0 {
			return f, badPacket
		}
	case "avc":
		if len(data) > 1500000 || len(f.Sets) != 0 && len(f.Sets) != 2 {
			return f, badPacket
		}
		for _, s := range f.Sets {
			if len(s) == 0 || len(s) > 4096 {
				return f, badPacket
			}
		}
	default:
		return f, badPacket
	}
	return f, nil
}
func (f picture) key() bool { return f.Codec == "jpeg" || len(f.Sets) == 2 }

func (c *connection) receiveFrame(e *Event) error {
	c.stats.received.Add(uint64(len(e.Body) + len(e.Data)))
	f, err := parsePicture(e.Body, e.Data)
	if err != nil {
		return err
	}
	c.frameMu.Lock()
	defer c.frameMu.Unlock()
	if c.paused || f.Stamp <= c.lastSample {
		return nil
	}
	if c.lastSample == 0 && !f.key() {
		return c.send("refresh", "", nil)
	}
	c.lastSample = f.Stamp
	now := time.Now()
	c.lastPicture.Store(&now)
	return c.deliver(e)
}
