package peer

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

// Exercise a real multi-frame H.264 sequence across negotiated Pion peers, then
// decode both copies and compare pixel checksums. ffmpeg is optional in CI.
func TestMediaDecodedPixels(t *testing.T) {
	ff, e := exec.LookPath("ffmpeg")
	if e != nil {
		t.Skip("ffmpeg unavailable")
	}
	run := func(args ...string) []byte {
		c := exec.Command(ff, append([]string{"-v", "error"}, args...)...)
		b, e := c.Output()
		if e != nil {
			t.Fatalf("ffmpeg %v: %v", args, e)
		}
		return b
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "src.h264")
	dst := filepath.Join(dir, "dst.h264")
	run("-f", "lavfi", "-i", "testsrc2=size=320x180:rate=30", "-frames:v", "30", "-c:v", "libx264", "-preset", "ultrafast", "-x264-params", "aud=1:keyint=10:bframes=0", "-f", "h264", src)
	b, _ := os.ReadFile(src)
	var frames [][]byte
	var f []byte
	for _, nal := range regexp.MustCompile("\\x00\\x00(?:\\x00)?\\x01").Split(string(b), -1) {
		if len(nal) == 0 {
			continue
		}
		if nal[0]&31 == 9 {
			if len(f) > 0 {
				frames = append(frames, f)
				f = nil
			}
			continue
		}
		f = binary.BigEndian.AppendUint32(f, uint32(len(nal)))
		f = append(f, nal...)
	}
	frames = append(frames, f)
	if len(frames) != 30 {
		t.Fatal(len(frames))
	}
	v, e := NewLink("", "")
	if e != nil {
		t.Fatal(e)
	}
	defer v.Close()
	h, e := NewLink("", "")
	if e != nil {
		t.Fatal(e)
	}
	defer h.Close()
	if e = v.EnableVideoReceiver(); e != nil {
		t.Fatal(e)
	}
	o, e := v.Offer()
	if e != nil {
		t.Fatal(e)
	}
	a, e := h.Answer(o)
	if e != nil {
		t.Fatal(e)
	}
	if e = v.Accept(a); e != nil || !v.Ready(5000) {
		t.Fatal(e)
	}
	// Join mid-GOP. The viewer must explicitly ask the sender for an IDR.
	if err := h.WriteVideo([]byte{1}, frames[1], 0); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !h.TakeVideoRefresh() {
		if time.Now().After(deadline) {
			t.Fatal("viewer failed to request keyframe after joining mid-GOP")
		}
		time.Sleep(5 * time.Millisecond)
	}
	var received []byte
	appendFrame := func(p []byte) {
		for u := p[5:]; len(u) > 0; {
			n := int(binary.BigEndian.Uint32(u))
			received = append(received, 0, 0, 0, 1)
			received = append(received, u[4:4+n]...)
			u = u[4+n:]
		}
	}
	done := make(chan error, 1)
	go func() {
		for i, f := range frames {
			if e := h.WriteVideo([]byte{byte(i + 1)}, f, int64(3000*(i+1))); e != nil {
				done <- e
				return
			}
			time.Sleep(32 * time.Millisecond)
		}
		done <- nil
	}()
	for i := range frames {
		p, e := v.ReadVideo(2000)
		if e != nil || len(p) < 6 || p[4] != byte(i+1) {
			t.Fatalf("frame %d meta/transport error, size %d: %v", i, len(p), e)
		}
		appendFrame(p)
	}
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(dst, received, 0600); e != nil {
		t.Fatal(e)
	}
	digest := func(path string) []byte { return run("-i", path, "-f", "hash", "-") }
	if !bytes.Equal(digest(src), digest(dst)) {
		t.Fatal("decoded pixel checksum changed")
	}
	t.Run("paused-reader", func(t *testing.T) {
		// Keep the connection alive but stop reading. Only six frames will
		// queue, so the full-queue recovery alone cannot solve this case.
		send := func(i int) {
			t.Helper()
			if err := h.WriteVideo([]byte{byte(i + 1)}, frames[i], int64(3000*(31+i))); err != nil {
				t.Fatal(err)
			}
		}
		await := func(n int) {
			t.Helper()
			deadline := time.Now().Add(2 * time.Second)
			for len(v.vid.packets) < n {
				if time.Now().After(deadline) {
					t.Fatalf("only %d queued, expected %d", len(v.vid.packets), n)
				}
				time.Sleep(time.Millisecond)
			}
		}
		for i := 0; i < 3; i++ {
			send(i)
		}
		await(3)
		time.Sleep(451 * time.Millisecond)
		send(20)
		// Wait for all six frames to have been assembled, not just sent.
		// The number still in the queue differs between implementations.
		send(21)
		send(22)
		limit := time.Now().Add(2 * time.Second)
		for v.planner.frames.Load() < 36 {
			if time.Now().After(limit) {
				t.Fatalf("only %d frames assembled", v.planner.frames.Load())
			}
			time.Sleep(time.Millisecond)
		}
		received = nil
		for i := 20; i <= 22; i++ {
			p, err := v.ReadVideoTimed(2000)
			if err != nil || len(p) < 22 {
				t.Fatalf("resume failed: size %d: %v", len(p), err)
			}
			t.Logf("resume frame=%d queuedUs=%d", p[20], binary.BigEndian.Uint64(p[8:16]))
			if p[20] != byte(i+1) {
				t.Fatalf("expected frame %d, saw %d", i+1, p[20])
			}
			appendFrame(p[16:])
		}
		if err := os.WriteFile(dst, received, 0600); err != nil {
			t.Fatal(err)
		}
		want := run("-i", src, "-vf", "trim=start_frame=20:end_frame=23", "-f", "hash", "-")
		if !bytes.Equal(want, digest(dst)) {
			t.Fatal("resumed pixels differ from original frames")
		}
	})
}

func TestLargeDesktopIDR(t *testing.T) {
	v, e := NewLink("", "")
	if e != nil {
		t.Fatal(e)
	}
	defer v.Close()
	h, e := NewLink("", "")
	if e != nil {
		t.Fatal(e)
	}
	defer h.Close()
	if e = v.EnableVideoReceiver(); e != nil {
		t.Fatal(e)
	}
	o, e := v.Offer()
	if e != nil {
		t.Fatal(e)
	}
	a, e := h.Answer(o)
	if e != nil {
		t.Fatal(e)
	}
	if e = v.Accept(a); e != nil || !v.Ready(5000) {
		t.Fatal("connect", e)
	}
	for i, size := range []int{598426, 1089267, 1486557} {
		b := binary.BigEndian.AppendUint32(nil, uint32(size-4))
		b = append(b, 0x65)
		b = append(b, bytes.Repeat([]byte{0xaa}, size-5)...)
		start := time.Now()
		if e = h.WriteVideo([]byte{1}, b, int64((i+1)*90000)); e != nil {
			t.Fatal(e)
		}
		out, e := v.ReadVideo(2000)
		if e != nil || len(out) != size+5 || !bytes.Equal(out[5:], b) {
			t.Fatalf("IDR %d got %d: %v", size, len(out), e)
		}
		t.Logf("%d bytes, loopback %s", size, time.Since(start))
	}
}

// A gap before the SEI belongs to the previous picture. A small independent
// frame may be the last picture sent when the desktop becomes static.
func TestRecoverLastIDRAfterGap(t *testing.T) {
	v, e := NewLink("", "")
	if e != nil {
		t.Fatal(e)
	}
	defer v.Close()
	h, e := NewLink("", "")
	if e != nil {
		t.Fatal(e)
	}
	defer h.Close()
	if e = v.EnableVideoReceiver(); e != nil {
		t.Fatal(e)
	}
	o, e := v.Offer()
	if e != nil {
		t.Fatal(e)
	}
	a, e := h.Answer(o)
	if e != nil {
		t.Fatal(e)
	}
	if e = v.Accept(a); e != nil || !v.Ready(5000) {
		t.Fatal("connect", e)
	}
	for i, bytesN := range []int{23, 30, 24000, 1300} {
		if i != 0 {
			h.vid.seq++
		}
		b := binary.BigEndian.AppendUint32(nil, uint32(bytesN+1))
		b = append(b, 0x65)
		b = append(b, bytes.Repeat([]byte{0xaa}, bytesN)...)
		if e = h.WriteVideo([]byte{byte(i)}, b, int64(i+1)*3000); e != nil {
			t.Fatal(e)
		}
		out, err := v.ReadVideo(500)
		if err != nil || len(out) != len(b)+5 || out[4] != byte(i) || !bytes.Equal(out[5:], b) {
			t.Fatalf("missing independent frame %d after packet gap, got %d bytes, %v", i, len(out), err)
		}
	}
}
