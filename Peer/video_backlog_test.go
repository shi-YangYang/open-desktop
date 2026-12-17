package peer

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"
)

// Exercise the same queue and both consumer APIs, without sleeping a real
// reader for hundreds of milliseconds or disclosing captured frame data.
func TestVideoReaderResume(t *testing.T) {
	for _, timed := range []bool{false, true} {
		for _, tc := range []struct {
			name string
			age  time.Duration
			key  bool
			want []byte
		}{
			{"pending-key", 451 * time.Millisecond, true, []byte{4, 5}},
			// Reproduce the long reader pause seen on the tablet simulator.
			// Only a completed independent picture can replace the old chain.
			{"tablet-resume", 1384 * time.Millisecond, true, []byte{4, 5}},
			{"tablet-pending-delta", 1384 * time.Millisecond, false, []byte{1, 2, 3, 4, 5}},
			{"no-key", 451 * time.Millisecond, false, []byte{1, 2, 3, 4, 5}},
			{"normal", 48 * time.Millisecond, true, []byte{1, 2, 3, 4, 5}},
			{"boundary", 100 * time.Millisecond, true, []byte{4, 5}},
			{"below", 100*time.Millisecond - time.Nanosecond, true, []byte{1, 2, 3, 4, 5}},
		} {
			name := "plain/"
			if timed {
				name = "timed/"
			}
			t.Run(name+tc.name, func(t *testing.T) {
				l := &Link{done: make(chan struct{})}
				l.vid.packets = make(chan receivedVideo, videoQueueSize)
				// Wrap the history and drain it before starting with a fresh queue.
				end := time.Now().Add(-20 * time.Millisecond)
				add := func(id byte, at time.Time, independent bool) {
					if !l.vid.enqueue(receivedVideo{[]byte{id}, at.Add(-time.Millisecond), at}, independent) {
						t.Fatalf("lost %d", id)
					}
				}
				for i := 0; i < 23; i++ {
					add(0, end.Add(-time.Second), true)
					<-l.vid.packets
				}
				add(1, end.Add(-tc.age), true)
				add(2, end.Add(-30*time.Millisecond), false)
				add(3, end.Add(-14*time.Millisecond), false)
				add(4, end, tc.key)
				add(5, end.Add(16*time.Millisecond), false)
				var got []byte
				for len(l.vid.packets) > 0 {
					var b []byte
					var err error
					if timed {
						b, err = l.ReadVideoTimed(100)
						if err != nil || len(b) != 17 || binary.BigEndian.Uint64(b[:8]) != 1000 {
							t.Fatal("bad timed frame", err)
						}
						b = b[16:]
					} else {
						b, err = l.ReadVideo(100)
					}
					if err != nil || len(b) != 1 {
						t.Fatal("bad frame", err)
					}
					got = append(got, b[0])
				}
				t.Logf("age=%s first=%d frames=%v", tc.age, got[0], got)
				if !bytes.Equal(got, tc.want) {
					t.Fatalf("got %v want %v", got, tc.want)
				}
			})
		}
	}
}
