//go:build !windows

package session

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func testFiles(t *testing.T, out *[]string) *FileTransfer {
	t.Helper()
	f := &FileTransfer{folder: t.TempDir(), send: func(s string) error { *out = append(*out, s); return nil }}
	t.Cleanup(f.Close)
	return f
}

func TestFileWindowTracksAckSpacing(t *testing.T) {
	w := fileWindow{limit: 2}
	now := time.Now()
	ack := func(count int, gap time.Duration, want int) {
		t.Helper()
		for range count {
			now = now.Add(gap)
			w.acknowledge(now)
		}
		if w.limit != want {
			t.Fatalf("after %d ACKs at %v: window = %d, want %d", count, gap, w.limit, want)
		}
	}
	ack(1, 500*time.Millisecond, 2) // latency alone isn't congestion
	ack(1, 10*time.Millisecond, 4)
	ack(4, 100*time.Millisecond, 1)
	ack(31, 20*time.Millisecond, 1)
	ack(1, 20*time.Millisecond, 2)
	ack(2, 10*time.Millisecond, 4)
	ack(4, 60*time.Millisecond, 2)
	ack(2, 120*time.Millisecond, 1)
	ack(1, 6*time.Second, 2) // slow link still gets a probe
}

func TestNativeFileWindow(t *testing.T) {
	for _, size := range []int{0, 1, fileBlock, fileBlock*7 + 109} {
		var queue, acks []string
		src, dst := testFiles(t, &queue), testFiles(t, &acks)
		id, err := src.Begin("杭州 1.txt")
		if err != nil {
			t.Fatal(err)
		}
		data := bytes.Repeat([]byte{0x42}, size)
		for pos := 0; pos < len(data); pos += fileBuffer {
			if err = src.AppendBytes(id, data[pos:min(pos+fileBuffer, len(data))]); err != nil {
				t.Fatal(err)
			}
		}
		if err = src.Offer(id); err != nil {
			t.Fatal(err)
		}
		dst.Receive(queue[0])
		queue = queue[1:]
		approved := dst.state.ID
		if dst.stage != nil || approved == id || dst.Accept(id) == nil {
			t.Fatal("accepted without a fresh local grant")
		}
		if err = dst.Accept(approved); err != nil {
			t.Fatal(err)
		}
		if _, err = dst.ReadBytes(approved, 0); err == nil {
			t.Fatal("unverified bytes available")
		}
		for len(queue)+len(acks) > 0 {
			if len(queue) > 4 {
				t.Fatal("window overflow")
			}
			if len(acks) > 0 {
				src.Receive(acks[0])
				acks = acks[1:]
			} else {
				dst.Receive(queue[0])
				queue = queue[1:]
			}
		}
		if dst.state.State != "verified" || src.state.ID != "" {
			t.Fatal("incomplete", src.state.State, dst.state.State)
		}
		var got []byte
		for len(got) < size {
			b, err := dst.ReadBytes(approved, int64(len(got)))
			if err != nil || len(b) == 0 {
				t.Fatal(err)
			}
			got = append(got, b...)
		}
		if !bytes.Equal(got, data) {
			t.Fatal("mismatched bytes")
		}
		if entries, err := os.ReadDir(dst.folder); err != nil || len(entries) != 0 {
			t.Fatal("visible temporary files")
		}
		dst.Saved(approved)
		if dst.stage != nil || dst.state.ID != "" {
			t.Fatal("retained staged data")
		}
		dst.Close()
		src.Close()
	}
}

func TestFileConsentIntegrityAndBounds(t *testing.T) {
	var queue []string
	dst := testFiles(t, &queue)
	for _, name := range []string{"../file", `a\b`, "..", "", ". ", "nul.txt", "LPT1", "a\u202e.exe", "x:y", strings.Repeat("😀", 91)} {
		if _, err := dst.Begin(name); err == nil {
			t.Fatal("accepted invalid name", name)
		}
	}
	id := uuid.NewString()
	n := int64(5)
	sum := sha256.Sum256([]byte("hello"))
	offer := filePacket{Type: "file", ID: id, Name: "1.bin", Op: "offer", Size: &n, SHA: hex.EncodeToString(sum[:])}
	feed := func(m filePacket) {
		m.ID = id
		m.Type = "file"
		raw, _ := json.Marshal(m)
		dst.Receive(string(raw))
	}
	n = -1
	feed(offer)
	if dst.state.ID != "" {
		t.Fatal("accepted negative size")
	}
	n = 5<<30 + 1
	feed(offer)
	if dst.state.State != "invited" || dst.state.Size != n || dst.stage != nil {
		t.Fatal("large offer must wait for consent without allocating storage")
	}
	dst.Cancel(dst.state.ID)
	n = 5
	feed(offer)
	old := dst.state.ID
	dst.Cancel(old)
	feed(offer)
	if dst.Accept(old) == nil {
		t.Fatal("stale consent")
	}
	if err := dst.Accept(dst.state.ID); err != nil {
		t.Fatal(err)
	}
	off := int64(0)
	feed(filePacket{Op: "chunk", Offset: &off, Data: []byte("Hallo")})
	feed(filePacket{Op: "end"})
	if dst.stage != nil || !strings.Contains(dst.state.Message, "校验失败") {
		t.Fatal("corrupt file accepted")
	}
	feed(offer)
	if err := dst.Accept(dst.state.ID); err != nil {
		t.Fatal(err)
	}
	off = 1
	feed(filePacket{Op: "chunk", Offset: &off, Data: []byte("hello")})
	if dst.stage != nil {
		t.Fatal("accepted out of order")
	}
}

func TestAutoReceiveCommitsBeforeAcknowledgement(t *testing.T) {
	var packets []string
	dst := testFiles(t, &packets)
	dst.AutoReceive()
	n := int64(0)
	hash := sha256.Sum256(nil)
	for _, save := range []bool{false, true} {
		id := uuid.NewString()
		send := func(msg filePacket) {
			msg.Type = "file"
			msg.ID = id
			b, _ := json.Marshal(msg)
			dst.Receive(string(b))
		}
		send(filePacket{Op: "offer", Name: "attachment.any", Size: &n, SHA: hex.EncodeToString(hash[:])})
		if dst.state.State != "receiving" || dst.stage == nil {
			t.Fatal("did not start automatically")
		}
		local := dst.state.ID
		packets = nil
		send(filePacket{Op: "end"})
		if len(packets) != 0 || dst.state.State != "verified" {
			t.Fatal("acknowledged before durable save")
		}
		want := "cancel"
		if save {
			dst.Saved(local)
			want = "verified"
		} else {
			dst.SaveFailed(local)
		}
		var result filePacket
		if len(packets) != 1 || json.Unmarshal([]byte(packets[0]), &result) != nil || result.Op != want || result.ID != id || dst.state.ID != "" || dst.stage != nil {
			t.Fatal("incorrect save result", want)
		}
	}
}

func TestSaveProgressIsOptInAndNotAReceipt(t *testing.T) {
	var packets []string
	dst := testFiles(t, &packets)
	dst.AutoReceive()
	data := []byte("abcdef")
	size, zero := int64(len(data)), int64(0)
	hash := sha256.Sum256(data)
	for _, track := range []bool{true, false} {
		id := uuid.NewString()
		send := func(p filePacket) {
			p.Type, p.ID = "file", id
			b, _ := json.Marshal(p)
			dst.Receive(string(b))
		}
		send(filePacket{Op: "offer", Name: "file", Size: &size, SHA: hex.EncodeToString(hash[:])})
		send(filePacket{Op: "chunk", Data: data, Offset: &zero})
		send(filePacket{Op: "end", TrackSave: track})
		if dst.nextSaveReport.IsZero() == track || dst.state.Done != 0 {
			t.Fatal("wrong progress negotiation or initial copy position")
		}
		packets = nil
		local := dst.state.ID
		dst.Saving(local, 3)
		dst.Saving(local, 2)
		dst.Saving(id, 4)
		dst.Saving(local, size)
		if dst.state.Done != 3 || len(packets) != 0 || dst.state.State != "verified" {
			t.Fatal("invalid progress or premature receipt")
		}
		dst.Saved(local)
		if len(packets) != 1 || !strings.Contains(packets[0], `"op":"verified"`) {
			t.Fatal("missing final receipt")
		}
	}
}
