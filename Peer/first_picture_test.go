package peer

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/pion/transport/v5/stdnet"
)

func openingPair(t *testing.T) (*Link, *Link, *lossNet) {
	t.Helper()
	base, err := stdnet.NewNet()
	if err != nil {
		t.Fatal(err)
	}
	n := &lossNet{Net: base}
	host, err := linkOnNetwork("", "", "auto", false, n)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	viewer, err := NewLink("", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(viewer.Close)
	viewer.EnableTrickle()
	if err = viewer.EnableVideoReceiver(); err != nil {
		t.Fatal(err)
	}
	offer, err := viewer.Offer()
	if err != nil {
		t.Fatal(err)
	}
	answer, err := host.Answer(offer)
	if err != nil {
		t.Fatal(err)
	}
	if err = viewer.Accept(answer); err != nil || !viewer.Ready(4000) || !host.Ready(4000) {
		t.Fatal("channel not ready", err)
	}
	return host, viewer, n
}

// Drop every SRTP packet of a small, independent first picture. Leave ICE,
// DTLS, control, and feedback untouched. No packet follows to reveal a gap.
func TestMissingWholeFirstPicture(t *testing.T) {
	host, viewer, n := openingPair(t)
	verifyOpeningLoss(t, viewer, host, n)
}

func verifyOpeningLoss(t *testing.T, viewer, host *Link, n *lossNet) {
	t.Helper()
	n.dropAllVideo.Store(true)
	idr := binary.BigEndian.AppendUint32(nil, 2601)
	idr = append(idr, 0x65)
	idr = append(idr, bytes.Repeat([]byte{0xB1}, 2600)...)
	if err := host.WriteVideo([]byte{1}, idr, 1000); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if data, err := viewer.ReadVideoTimed(600); err != nil || len(data) > 1 || viewer.FirstPacketAge() != -1 || n.dropped.Load() == 0 {
		t.Fatal("drop fixture", err, len(data), n.dropped.Load())
	}
	n.dropAllVideo.Store(false)
	for !host.TakeVideoRefresh() {
		if time.Since(start) > 1200*time.Millisecond {
			t.Fatal("no request for missing first picture", viewer.VideoDiagnostics())
		}
		time.Sleep(5 * time.Millisecond)
	}
	sent := time.Duration(viewer.wire.lastRefresh.Load()-viewer.vid.openingRead.Load()) * time.Microsecond
	if sent < 500*time.Millisecond || sent > 1000*time.Millisecond {
		t.Fatal("unexpected first request time", sent)
	}
	t.Log("first request", sent)
	if err := host.WriteVideo([]byte{2}, idr, 1001); err != nil {
		t.Fatal(err)
	}
	got, err := viewer.ReadVideo(500)
	if err != nil || len(got) < 5 || got[4] != 2 || !bytes.Equal(got[5:], idr) {
		t.Fatalf("invalid replacement: %v, length %d", err, len(got))
	}
	if viewer.FirstPacketAge() < 0 || !viewer.Ready(100) || viewer.wire.refreshCount.Load() != 1 {
		t.Fatal("wrong delivery", viewer.VideoDiagnostics())
	}
	if _, err = viewer.ReadVideo(610); err != nil || host.TakeVideoRefresh() || viewer.wire.refreshCount.Load() != 1 {
		t.Fatal("idle picture triggered another request", err)
	}
}

func TestOpeningRefreshBounded(t *testing.T) {
	host, viewer, _ := openingPair(t)
	// No read yet, so even a fully established idle link must not ask for video.
	time.Sleep(510 * time.Millisecond)
	if host.TakeVideoRefresh() || viewer.vid.openingRead.Load() != 0 {
		t.Fatal("unsolicited feedback")
	}
	for i, wait := range []int{660, 640, 900} {
		got, err := viewer.ReadVideo(wait)
		want := int64(min(i+1, 2))
		if err != nil || len(got) != 1 || got[0] != 0 || host.TakeVideoRefresh() != (i < 2) || viewer.wire.refreshCount.Load() != want {
			t.Fatal("unanswered feedback", i, err, viewer.VideoDiagnostics())
		}
		if viewer.FirstPacketAge() != -1 || viewer.wire.ssrc.Load() != 0 || !viewer.Ready(50) {
			t.Fatal("video statistics changed without RTP")
		}
	}
}

func TestOpeningRefreshSuppressed(t *testing.T) {
	host, viewer, _ := openingPair(t)
	host.ReportCaptureFailure()
	if err := host.Send([]byte("after")); err != nil {
		t.Fatal(err)
	}
	if msg, err := viewer.Read(1500); err != nil || string(msg) != "after" || !viewer.CaptureFailed() {
		t.Fatal("missing capture failure", err)
	}
	if _, err := viewer.ReadVideo(630); err != nil || viewer.wire.refreshCount.Load() != 0 || host.TakeVideoRefresh() {
		t.Fatal("requested video after capture failure", err)
	}
}

func TestOpeningRefreshCloseAndExpiry(t *testing.T) {
	host, viewer, _ := openingPair(t)
	now := time.Now()
	if viewer.openingDeadline(now) != 500*time.Millisecond || viewer.openingDeadline(now.Add(2100*time.Millisecond)) != 0 {
		t.Fatal("late reader incorrectly scheduled repair")
	}
	viewer.Close()
	if viewer.openingDeadline(now.Add(750*time.Millisecond)) != 0 || viewer.wire.refreshCount.Load() != 0 || host.TakeVideoRefresh() {
		t.Fatal("requested video after close or timeout")
	}
}
