package main

import (
	"bytes"
	"fmt"
	"github.com/gorilla/websocket"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const fixtureID = "00000000-0000-4000-8000-000000000001"

func BenchmarkRelayFrame(b *testing.B) {
	for _, size := range []int{16384, 262144} {
		b.Run(fmt.Sprintf("%dKiB", size/1024), func(b *testing.B) {
			handler, host, viewer := fixtureRoom(b)
			srv := httptest.NewServer(handler)
			defer srv.Close()
			base := "ws" + strings.TrimPrefix(srv.URL, "http") + "/v1/preview/" + fixtureID + "/" + fixtureID + "/"
			dial := func(role, tok string) *websocket.Conn {
				c, _, err := websocket.DefaultDialer.Dial(base+role, http.Header{"Authorization": []string{"Bearer " + tok}})
				if err != nil {
					b.Fatal(err)
				}
				b.Cleanup(func() { c.Close() })
				return c
			}
			h := dial("host", host)
			v := dial("viewer", viewer)
			payload := bytes.Repeat([]byte("opaque01"), size/8)
			got := make([]byte, size+1)
			round := func() {
				if err := h.WriteMessage(websocket.BinaryMessage, payload); err != nil {
					b.Fatal(err)
				}
				v.SetReadDeadline(time.Now().Add(5 * time.Second))
				kind, r, err := v.NextReader()
				if err != nil || kind != websocket.BinaryMessage {
					b.Fatal(kind, err)
				}
				n, err := io.ReadFull(r, got)
				if n != size || err != io.ErrUnexpectedEOF || !bytes.Equal(got[:n], payload) {
					b.Fatal(n, err)
				}
			}
			for i := 0; i < 8; i++ {
				round()
			}
			b.SetBytes(int64(size))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				payload[0] = byte(i)
				round()
			}
			b.StopTimer()
		})
	}
}
