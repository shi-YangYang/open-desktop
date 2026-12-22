package session

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"spark-sharkode/internal/relay"
)

const (
	maxVideo     = 3_400_000
	maxSendCache = 512 << 10
	maxBody      = 64*1024 - 128
)

var badPacket = errors.New("无效的远程桌面数据")

// Each authenticated connection uses fresh keys per direction and an implicit
// ordered nonce. The relay cannot read, duplicate or reorder application data.
type direction struct {
	box cipher.AEAD
	seq uint64
}

func newDirection(key, salt []byte, identity string) (direction, error) {
	secret, err := hkdf.Key(sha256.New, key, salt, identity, 32)
	if err != nil {
		return direction{}, err
	}
	block, err := aes.NewCipher(secret)
	if err != nil {
		return direction{}, err
	}
	box, err := cipher.NewGCM(block)
	return direction{box: box}, err
}
func (d *direction) nonce() []byte {
	var n [12]byte
	d.seq++
	binary.BigEndian.PutUint64(n[4:], d.seq)
	return n[:]
}

type wire struct {
	maxRead int
	conn    *websocket.Conn
	sendMu  sync.Mutex
	sendBuf []byte // owned by the synchronous writer under sendMu
	tx, rx  direction
}

func (l *Link) dial(ctx context.Context) (*wire, error) {
	role, other := "viewer", "host"
	if l.host {
		role, other = other, role
	}
	path := "/v1/preview/" + l.grant.Device + "/" + l.grant.Session + "/"
	dialer := l.dialer
	if dialer == nil {
		dialer = websocket.DefaultDialer
	}
	d := *dialer
	d.Subprotocols = []string{relay.Protocol}
	d.HandshakeTimeout = 6 * time.Second
	if l.host {
		d.WriteBufferSize = 32 << 10
	} else {
		d.ReadBufferSize = 32 << 10
	}
	c, resp, err := d.DialContext(ctx, "wss"+strings.TrimPrefix(l.endpoint, "https")+path+role, http.Header{"Authorization": {"Bearer " + l.grant.Token}})
	if err != nil {
		if resp != nil {
			resp.Body.Close()
			if l.host && resp.StatusCode == http.StatusGone && resp.Header.Get(relay.ViewerLeftHeader) == "1" {
				l.reoffer.Store(true)
			}
			if resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 410 {
				return nil, expired
			}
		}
		return nil, err
	}
	w := &wire{conn: c, maxRead: 64 << 10}
	if !l.host {
		w.maxRead = 3_500_000
	}
	// DialContext no longer owns the socket during our peer handshake.
	// A cancelled pairing must not wait out the ten-second read deadline.
	interrupt := context.AfterFunc(ctx, func() { c.Close() })
	err = w.handshake(l, scheme+path, role, other)
	if !interrupt() {
		return nil, ctx.Err()
	}
	if err != nil || ctx.Err() != nil {
		if err == nil {
			err = ctx.Err()
		}
		c.Close()
		return nil, err
	}
	return w, nil
}

func (w *wire) handshake(l *Link, id, role, other string) error {
	c := w.conn
	c.SetReadLimit(int64(w.maxRead))
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	c.SetWriteDeadline(time.Now().Add(4 * time.Second))
	var seed [32]byte
	rand.Read(seed[:])
	proof := func(name string, random []byte) []byte {
		sign := hmac.New(sha256.New, l.key[:])
		sign.Write([]byte(id + name))
		sign.Write(random)
		return sign.Sum(nil)
	}
	if err := c.WriteMessage(websocket.BinaryMessage, append(seed[:], proof(role, seed[:])...)); err != nil {
		return err
	}
	kind, data, err := c.ReadMessage()
	if err != nil {
		return err
	}
	if kind != websocket.BinaryMessage || len(data) != 64 || !hmac.Equal(proof(other, data[:32]), data[32:]) {
		return badPacket
	}
	a, b := seed[:], data[:32]
	if !l.host {
		a, b = b, a
	}
	salt := append(a[:32:32], b...)
	w.tx, err = newDirection(l.key[:], salt, id+role)
	if err != nil {
		return err
	}
	w.rx, err = newDirection(l.key[:], salt, id+other)
	if err != nil {
		return err
	}
	if err = w.send("hello", "", nil); err != nil {
		return err
	}
	packet, err := w.receive()
	if err != nil {
		return err
	}
	if packet.Kind != "hello" {
		return badPacket
	}
	return nil
}

// One small header followed by raw AVCC/JPEG. Seal in-place, no Base64 or
// nested serialization of pictures. Only control messages carry JSON.
func packet(buf []byte, prefix int, kind, body string, data []byte) []byte {
	need := prefix + 5 + len(kind) + len(body) + len(data) + 16
	if cap(buf) < need {
		buf = make([]byte, need)
	}
	b := buf[:prefix+5]
	b[prefix] = byte(len(kind))
	binary.BigEndian.PutUint32(b[prefix+1:], uint32(len(body)))
	b = append(b, kind...)
	b = append(b, body...)
	return append(b, data...)
}
func unpack(b []byte) (*Event, error) {
	if len(b) < 5 {
		return nil, badPacket
	}
	k, n := int(b[0]), int(binary.BigEndian.Uint32(b[1:]))
	if k < 1 || k > 32 || n < 0 || n > maxBody || 5+k+n > len(b) {
		return nil, badPacket
	}
	e := &Event{Kind: string(b[5 : 5+k]), Body: string(b[5+k : 5+k+n]), Data: b[5+k+n:]}
	if (e.Kind != "frame" && len(e.Data) > 0) || len(e.Data) > maxVideo {
		return nil, badPacket
	}
	return e, nil
}
func (w *wire) send(kind, body string, data []byte) error {
	w.sendMu.Lock()
	defer w.sendMu.Unlock()
	// The caller and the receive queue retain their own bytes. Only reuse
	// the encrypted send buffer, never the input or a delivered Event.
	b := packet(w.sendBuf, 4, kind, body, data)
	binary.BigEndian.PutUint32(b, uint32(len(b)-4+w.tx.box.Overhead()))
	sealed := w.tx.box.Seal(b[4:4], w.tx.nonce(), b[4:], b[:4])
	b = b[:4+len(sealed)]
	if cap(b) <= maxSendCache {
		w.sendBuf = b[:0]
	}
	w.conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	return w.conn.WriteMessage(websocket.BinaryMessage, b)
}
func (w *wire) receive() (*Event, error) {
	w.conn.SetReadDeadline(time.Now().Add(14 * time.Second))
	kind, r, err := w.conn.NextReader()
	if err != nil {
		return nil, err
	}
	if kind != websocket.BinaryMessage {
		return nil, badPacket
	}
	// The size is already visible on the wire. Authenticate it, cap it before
	// allocating, then read once and decrypt in place even for fragmented IDRs.
	var size [4]byte
	if _, err = io.ReadFull(r, size[:]); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint32(size[:]))
	if n < 6+w.rx.box.Overhead() || n > w.maxRead-4 {
		return nil, badPacket
	}
	raw := make([]byte, n+1)
	if got, readErr := io.ReadFull(r, raw); got != n || readErr != io.ErrUnexpectedEOF {
		// A socket can close between relay fragments. Discard the partial
		// picture, but let Link.run reconnect just as it does for a broken
		// header. A completed message of the wrong length is still fatal.
		var closed *websocket.CloseError
		var network net.Error
		if errors.As(readErr, &closed) || errors.As(readErr, &network) {
			return nil, readErr
		}
		return nil, badPacket
	}
	plain, err := w.rx.box.Open(raw[:0], w.rx.nonce(), raw[:n], size[:])
	if err != nil {
		return nil, badPacket
	}
	return unpack(plain)
}
