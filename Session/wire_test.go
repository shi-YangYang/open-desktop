package session

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

// Exercise the native encrypted wire in isolation; neither desktop capture
// nor the public network is involved.
func localWire(tb testing.TB) (*wire, *wire) {
	tb.Helper()
	peer := make(chan *websocket.Conn, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{ReadBufferSize: 32 << 10}
		c, err := up.Upgrade(w, r, nil)
		if err == nil {
			peer <- c
		}
	}))
	tb.Cleanup(srv.Close)
	dialer := websocket.Dialer{WriteBufferSize: 32 << 10}
	c, _, err := dialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		tb.Fatal(err)
	}
	other := <-peer
	tb.Cleanup(func() { c.Close(); other.Close() })
	d, err := newDirection(make([]byte, 32), make([]byte, 64), "local fixture")
	if err != nil {
		tb.Fatal(err)
	}
	return &wire{conn: c, tx: d}, &wire{conn: other, rx: d, maxRead: 3_500_000}
}

func BenchmarkEncryptedFrame(b *testing.B) {
	for _, size := range []int{16 << 10, 256 << 10} {
		b.Run(fmt.Sprintf("%dKiB", size>>10), func(b *testing.B) {
			tx, rx := localWire(b)
			raw := bytes.Repeat([]byte("frame123"), size/8)
			read := make(chan error, 1)
			go func() {
				for range b.N {
					event, err := rx.receive()
					if err == nil && (event.Kind != "frame" || event.Body != "fixture" || !bytes.Equal(event.Data, raw)) {
						err = badPacket
					}
					read <- err
					if err != nil {
						return
					}
				}
			}()
			b.SetBytes(int64(size))
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if err := tx.send("frame", "fixture", raw); err != nil {
					b.Fatal(err)
				}
				if err := <-read; err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestEncryptedFrameOwnership(t *testing.T) {
	tx, rx := localWire(t)
	sizes := []int{2, 64 << 10, 1 << 20, 4096, 768 << 10, 4}
	done := make(chan error, len(sizes))
	inputs := make([][]byte, len(sizes))
	for i, n := range sizes {
		inputs[i] = bytes.Repeat([]byte{byte(i + 1)}, n)
		go func(i int) { done <- tx.send("frame", fmt.Sprint(i), inputs[i]) }(i)
	}
	events := make(map[string][]byte)
	for range sizes {
		received, err := rx.receive()
		if err != nil {
			t.Fatal(err)
		}
		events[received.Body] = received.Data
	}
	for range sizes {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	for i, n := range sizes {
		expected := bytes.Repeat([]byte{byte(i + 1)}, n)
		if !bytes.Equal(expected, inputs[i]) || !bytes.Equal(expected, events[fmt.Sprint(i)]) {
			t.Fatal("caller or earlier receive data changed")
		}
	}
	if cap(tx.sendBuf) > maxSendCache || cap(tx.sendBuf) < 64<<10 {
		t.Fatalf("unexpected buffer capacity: %d", cap(tx.sendBuf))
	}
}

// The relay streams one WebSocket message in fragments. Only a completed
// message can be called malformed; a broken transport must allow reconnection.
func TestInterruptedVideoRead(t *testing.T) {
	for _, complete := range []bool{false, true} {
		t.Run(map[bool]string{false: "socket_closed", true: "short_message"}[complete], func(t *testing.T) {
			tx, rx := localWire(t)
			writer, err := tx.conn.NextWriter(websocket.BinaryMessage)
			if err != nil {
				t.Fatal(err)
			}
			// Flush one full 32 KiB fragment, leaving the rest unsent.
			part := make([]byte, (32<<10)+1)
			binary.BigEndian.PutUint32(part, 172015)
			if _, err := writer.Write(part); err != nil {
				t.Fatal(err)
			}
			if complete {
				err = writer.Close()
			} else {
				err = tx.conn.Close()
			}
			if err != nil {
				t.Fatal(err)
			}
			event, err := rx.receive()
			if event != nil || err == nil {
				t.Fatal("incomplete frame delivered")
			}
			var closed *websocket.CloseError
			if complete && !errors.Is(err, badPacket) {
				t.Fatalf("short message: %v, want badPacket", err)
			}
			if !complete && !errors.As(err, &closed) {
				t.Fatalf("socket interruption: %v, want WebSocket close", err)
			}
		})
	}
}
