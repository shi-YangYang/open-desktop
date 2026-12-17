package peer

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestTrickleGeneration(t *testing.T) {
	a, e := NewViewerLink("", "", "auto", false)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	a.EnableTrickle()
	o, e := a.Offer()
	if e != nil || !strings.Contains(o, trickleAttribute) {
		t.Fatal(e)
	}
	b, e := NewAnswerLink("", o)
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
	ans, e := b.Answer(o)
	if e != nil {
		t.Fatal(e)
	}
	if e = a.Accept(ans); e != nil {
		t.Fatal(e)
	}
	var u candidateUpdate
	for i := 0; i < 100; i++ {
		if json.Unmarshal([]byte(a.CandidateBatch()), &u) == nil && u.Complete {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !u.Complete || len(u.Lines) == 0 {
		t.Fatal("missing candidates")
	}
	for _, invalid := range []string{"{}", strings.Repeat(" ", 20481), strings.Replace(a.CandidateBatch(), u.Generation, "another", 1)} {
		if b.ApplyBatch(invalid) == nil {
			t.Fatal("bad generation or limit")
		}
	}
	wrong := candidateUpdate{Generation: u.Generation, Lines: []string{u.Lines[0] + " ufrag stale"}}
	stale, _ := json.Marshal(wrong)
	if b.ApplyBatch(string(stale)) == nil {
		t.Fatal("wrong line generation")
	}
	mixed, _ := json.Marshal(candidateUpdate{Generation: u.Generation, Complete: true, Lines: []string{"4 1 udp 2122260223 192.0.2.9 51300 typ host", "invalid"}})
	if b.ApplyBatch(string(mixed)) == nil || b.updates.applied != 0 || b.updates.remoteDone || !b.updates.lastRemote.IsZero() {
		t.Fatal("partial batch committed")
	}
	early := u
	early.Complete = false
	early.Lines = early.Lines[:1]
	first, _ := json.Marshal(early)
	for _, raw := range []string{string(first), string(first), a.CandidateBatch(), string(first)} {
		if e = b.ApplyBatch(raw); e != nil {
			t.Fatal(e)
		}
	}
	if b.updates.applied > len(u.Lines) || !b.updates.remoteDone {
		t.Fatal("replayed or regressed update")
	}
	if e = a.ApplyBatch(b.CandidateBatch()); e != nil {
		t.Fatal(e)
	}
	if !a.ViewerReady(5000) || !b.Ready(5000) {
		t.Fatal("handshake")
	}
	b.ReportCaptureFailure()
	if e = b.Send([]byte("normal reply")); e != nil {
		t.Fatal(e)
	}
	if raw, e := a.Read(2000); e != nil || string(raw) != "normal reply" || !a.CaptureFailed() || b.CaptureFailed() || a.retryDiscovery() {
		t.Fatal("capture status leaked into reply or healthy path abandoned", e)
	}
	b.Close()
	if b.CandidateBatch() != "" || b.ApplyBatch(a.CandidateBatch()) == nil {
		t.Fatal("closed session accepted batch")
	}
}

func TestLateDualStackCandidates(t *testing.T) {
	var s strings.Builder
	for i := 1; i <= 64; i++ {
		fmt.Fprintf(&s, "a=candidate:%d 1 udp 42 10.0.0.%d 3000 typ host\r\n", i, i)
	}
	early := snapshotLines(s.String(), nil, false)
	if len(early) != 42 {
		t.Fatal(len(early))
	}
	for _, c := range []string{"2001:db8::1 3000 typ host", "198.51.100.1 4000 typ srflx", "2001:db8::1 4001 typ srflx"} {
		fmt.Fprintf(&s, "a=candidate:66 1 udp 42 %s\r\n", c)
	}
	final := snapshotLines(s.String(), early, true)
	if len(final) != 48 || !strings.Contains(strings.Join(final, " "), "2001:db8::1 4001 typ srflx") || strings.Join(final[:42], " ") != strings.Join(early, " ") {
		t.Fatal(final)
	}
}
