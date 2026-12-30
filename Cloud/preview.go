package main

import (
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/gorilla/websocket"
	"spark-sharkode/internal/relay"
)

// A room joins exactly two outbound, authenticated connections. Neither device
// addresses nor the encrypted contents of a session are persisted.
type liveRoom struct {
	peers       [2]*websocket.Conn
	ready, done chan struct{}
}

// Caller holds g.mu. Delayed cleanup of an old socket must not close a reconnect.
func (g *gateway) detach(p *pairing, room *liveRoom) {
	if p.room != room {
		return
	}
	p.room = nil
	if g.devices[p.id] == p {
		p.awaitingPeers(time.Now())
	}
	close(room.done)
	for _, c := range room.peers {
		if c != nil {
			c.Close()
		}
	}
}
func (g *gateway) livePreview(w http.ResponseWriter, r *http.Request) {
	role := r.PathValue("role")
	if role != "host" && role != "viewer" {
		w.WriteHeader(400)
		return
	}
	host := role == "host"
	index := 0
	if host {
		index = 1
	}
	g.mu.Lock()
	id := r.PathValue("device")
	p := g.devices[id]
	if p == nil && host {
		if hash, ok := g.departures[id]; ok && authorized(r, hash) {
			delete(g.departures, id)
			g.mu.Unlock()
			w.Header().Set(relay.ViewerLeftHeader, "1")
			w.WriteHeader(http.StatusGone)
			return
		}
	}
	if p == nil || !g.validPair(p) || p.session != r.PathValue("session") || p.viewer == [32]byte{} || !time.Now().Before(p.deadline()) {
		g.mu.Unlock()
		w.WriteHeader(401)
		return
	}
	expected := p.viewer
	if host {
		expected = p.host
	}
	if !authorized(r, expected) {
		g.mu.Unlock()
		w.WriteHeader(403)
		return
	}
	// Only viewers used to initiate a separate transport. A legacy host
	// can still serve an updated viewer without ever switching routes.
	if !host && !slices.Contains(websocket.Subprotocols(r), relay.Protocol) {
		g.mu.Unlock()
		http.Error(w, "请更新主控端后重新连接", http.StatusGone)
		return
	}
	if p.room != nil && p.room.peers[index] != nil {
		g.mu.Unlock()
		w.WriteHeader(409)
		return
	}
	g.mu.Unlock()
	select {
	case g.requests <- struct{}{}:
		defer func() { <-g.requests }()
	default:
		w.WriteHeader(503)
		return
	}
	// Match buffers to the direction. Gorilla's ReaderFrom writes directly into
	// the destination frame buffer. Avoid both an extra copy and 4 KiB writes for
	// pictures; keep input and acknowledgments small. No ciphertext compression.
	upgrade := websocket.Upgrader{HandshakeTimeout: 5 * time.Second, Subprotocols: []string{relay.Protocol}}
	if host {
		upgrade.ReadBufferSize = 32 << 10
	} else {
		upgrade.WriteBufferSize = 32 << 10
	}
	socket, err := upgrade.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer socket.Close()
	g.mu.Lock()
	if g.devices[p.id] != p || !g.validPair(p) || !time.Now().Before(p.deadline()) {
		g.mu.Unlock()
		return
	}
	room := p.room
	if room == nil {
		room = &liveRoom{ready: make(chan struct{}), done: make(chan struct{})}
		p.room = room
	}
	if room.peers[index] != nil {
		g.mu.Unlock()
		return
	}
	room.peers[index] = socket
	if room.peers[1-index] != nil {
		p.joined()
		g.rememberPair(p)
		close(room.ready)
	}
	g.mu.Unlock()
	defer func() { g.mu.Lock(); g.detach(p, room); g.mu.Unlock() }()
	select {
	case <-room.ready:
	case <-time.After(8 * time.Second):
		return
	case <-room.done:
		return
	}
	peer := room.peers[1-index]
	limit := int64(64 << 10)
	if host {
		limit = 3_500_000
	}
	socket.SetReadLimit(limit)
	for {
		socket.SetReadDeadline(time.Now().Add(20 * time.Second))
		kind, reader, err := socket.NextReader()
		if err != nil || kind != websocket.BinaryMessage {
			return
		}
		peer.SetWriteDeadline(time.Now().Add(4 * time.Second))
		writer, err := peer.NextWriter(kind)
		if err != nil {
			return
		}
		// On a truncated frame tear down both sockets, never finalize a partial message.
		n, err := io.Copy(writer, reader)
		if err != nil || writer.Close() != nil {
			return
		}
		// Count successfully forwarded ciphertext, not decoded frames.
		if g.admin != nil {
			if host {
				p.toViewer.Add(uint64(n))
				g.toViewer.Add(uint64(n))
			} else {
				p.toHost.Add(uint64(n))
				g.toHost.Add(uint64(n))
			}
		}
	}
}
