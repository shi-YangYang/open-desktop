package peer

import (
	"bytes"
	"testing"
	"time"
)

func TestInputIndependentOfUnreadPreview(t *testing.T) {
	a, e := NewLink("", "")
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	b, e := NewLink("", "")
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
	offer, e := a.Offer()
	if e != nil {
		t.Fatal(e)
	}
	answer, e := b.Answer(offer)
	if e != nil {
		t.Fatal(e)
	}
	if e = a.Accept(answer); e != nil || !a.Ready(5000) {
		t.Fatal("connect", e)
	}
	if e = a.Send([]byte("unread preview request")); e != nil {
		t.Fatal(e)
	}
	if e = a.OpenInput(); e != nil {
		t.Fatal(e)
	}
	until := time.Now().Add(4 * time.Second)
	for !a.InputReady() && time.Now().Before(until) {
		time.Sleep(time.Millisecond * 5)
	}
	for _, msg := range []string{"position", "click", "key"} {
		if e = a.SendInput([]byte(msg)); e != nil {
			t.Fatal(e)
		}
		got, e := b.ReadInput(1500)
		if e != nil || !bytes.Equal(got, []byte(msg)) {
			t.Fatal(string(got), e)
		}
	}
	if e = b.SendInput([]byte("ack")); e != nil {
		t.Fatal(e)
	}
	got, e := a.ReadInput(1500)
	if e != nil || string(got) != "ack" {
		t.Fatal(string(got), e)
	}
	got, e = b.Read(1500)
	if e != nil || string(got) != "unread preview request" {
		t.Fatal(string(got), e)
	}
	go func() {
		msg, err := b.Read(2000)
		if err == nil {
			_ = b.Send(msg)
		}
	}()
	payload := bytes.Repeat([]byte("a"), 256<<10)
	if reply, err := a.Exchange(payload, 3000); err != nil || !bytes.Equal(reply, payload) {
		t.Fatal(err)
	}
	if _, err := a.Exchange([]byte("timeout"), 20); err == nil {
		t.Fatal("expected timeout")
	}
	if _, err := a.Exchange([]byte("late"), 20); err == nil {
		t.Fatal("reused stale channel")
	}
}

func TestPushedH264WhilePreviewUnread(t *testing.T) {
	viewer, e := NewLink("", "")
	if e != nil {
		t.Fatal(e)
	}
	defer viewer.Close()
	host, e := NewLink("", "")
	if e != nil {
		t.Fatal(e)
	}
	defer host.Close()
	if e = viewer.EnableVideoReceiver(); e != nil {
		t.Fatal(e)
	}
	o, e := viewer.Offer()
	if e != nil {
		t.Fatal(e)
	}
	ans, e := host.Answer(o)
	if e != nil {
		t.Fatal(e)
	}
	if e = viewer.Accept(ans); e != nil || !viewer.Ready(5000) {
		t.Fatal(e)
	}
	meta := []byte("frame-id")
	frame := append([]byte{0, 0, 8, 0, 0x65}, bytes.Repeat([]byte{0xaa}, 2047)...)
	for i := 0; i < 6; i++ {
		if e = host.WriteVideo(meta, frame, int64(1500*i)); e != nil {
			t.Fatal(e)
		}
		time.Sleep(15 * time.Millisecond)
	}
	got, e := viewer.ReadVideo(2000)
	if e != nil || len(got) < 4 || !bytes.Equal(got[4:], append(meta, frame...)) {
		t.Fatalf("media mismatch len=%d err=%v", len(got), e)
	}
}
