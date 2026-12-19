package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/binary"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

//go:embed panel/encoder.js
var encoderScript []byte

var errNoEncoder = errors.New("本机暂不支持 H.264")

// One in flight, no queue of raw frames. The private local WebSocket is
// separate from the encrypted session; it is not a relay protocol endpoint.
type encoderBridge struct {
	mu     sync.Mutex
	ws     *websocket.Conn
	serial uint32
	ref    uint32
}

func (p *panel) encoderRoutes(mux *http.ServeMux, addr, route string) {
	mux.HandleFunc("GET "+route+"encoder.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(encoderScript)
	})
	mux.HandleFunc("GET "+route+"encoder", p.signedIn(func(w http.ResponseWriter, r *http.Request) {
		ws, err := localSocket(addr, w, r)
		if err != nil {
			return
		}
		ws.SetReadLimit(1_500_004)
		b := &p.codec
		b.mu.Lock()
		if b.ws != nil {
			b.ws.Close()
		}
		b.ws = ws
		b.ref = 0
		b.mu.Unlock()
		// Ownership passes to encode. Read and write are serialized together.
	}))
}
func (b *encoderBridge) reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ref = 0
	if b.ws != nil {
		_ = b.ws.SetWriteDeadline(time.Now().Add(300 * time.Millisecond))
		if b.ws.WriteMessage(websocket.TextMessage, []byte("stop")) != nil {
			b.ws.Close()
			b.ws = nil
		}
	}
}

func (b *encoderBridge) encode(ctx context.Context, p *pixelCache, fps, bitrate int, key bool) (data []byte, sets [][]byte, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ws := b.ws
	if ws == nil {
		return nil, nil, errNoEncoder
	}
	stop := context.AfterFunc(ctx, func() { ws.Close() })
	defer func() {
		if !stop() || err != nil {
			ws.Close()
			b.ws = nil
		}
	}()
	b.serial++
	var head [16]byte
	if key {
		head[0] = 1
	}
	payload := p.bgra
	if b.ref != 0 && p.rows.base == b.ref && len(p.rows.patch) > 0 {
		head[1] = 1
		payload = p.rows.patch
	}
	b.ref = 0
	binary.BigEndian.PutUint16(head[2:], uint16(p.width))
	binary.BigEndian.PutUint16(head[4:], uint16(p.height))
	binary.BigEndian.PutUint16(head[6:], uint16(fps))
	binary.BigEndian.PutUint32(head[8:], uint32(bitrate))
	binary.BigEndian.PutUint32(head[12:], b.serial)
	deadline := time.Now().Add(1500 * time.Millisecond)
	_ = ws.SetWriteDeadline(deadline)
	_ = ws.SetReadDeadline(deadline)
	w, err := ws.NextWriter(websocket.BinaryMessage)
	if err != nil {
		return nil, nil, err
	}
	if _, err = w.Write(head[:]); err != nil {
		return nil, nil, err
	}
	if _, err = w.Write(payload); err != nil {
		return nil, nil, err
	}
	if err = w.Close(); err != nil {
		return nil, nil, err
	}
	kind, reply, err := ws.ReadMessage()
	if err != nil {
		return nil, nil, err
	}
	if kind != websocket.BinaryMessage || len(reply) <= 4 || binary.BigEndian.Uint32(reply) != b.serial {
		return nil, nil, invalidVideo
	}
	data, sets, err = parseAnnexB(reply[4:], key)
	if err == nil && len(p.bgra) <= 16<<20 {
		b.ref = b.serial
		p.rows.ref = b.serial
	}
	return
}

func parseAnnexB(src []byte, key bool) ([]byte, [][]byte, error) {
	var sps, pps []byte
	idr, slice := false, false
	out := make([]byte, 0, len(src)+16)
	prefix := []byte{0, 0, 1}
	start := bytes.Index(src, prefix)
	if start < 0 || start > 1 || start == 1 && src[0] != 0 {
		return nil, nil, invalidVideo
	}
	for n := 0; start < len(src); n++ {
		if n > 1024 {
			return nil, nil, invalidVideo
		}
		start += 3
		next := bytes.Index(src[start:], prefix)
		if next < 0 {
			next = len(src)
		} else {
			next += start
		}
		end := next
		if next < len(src) && end > start && src[end-1] == 0 {
			end--
		}
		if end <= start {
			return nil, nil, invalidVideo
		}
		unit := src[start:end]
		start = next
		switch unit[0] & 31 {
		case 7:
			sps = unit
			continue
		case 8:
			pps = unit
			continue
		case 5:
			idr = true
			slice = true
		case 1:
			slice = true
		}
		out = binary.BigEndian.AppendUint32(out, uint32(len(unit)))
		out = append(out, unit...)
	}
	if !slice || key && !idr || len(out) > 1500000 {
		return nil, nil, invalidVideo
	}
	if idr {
		if len(sps) < 4 || len(sps) > 4096 || len(pps) == 0 || len(pps) > 4096 {
			return nil, nil, invalidVideo
		}
		return out, [][]byte{sps, pps}, nil
	}
	return out, nil, nil
}
