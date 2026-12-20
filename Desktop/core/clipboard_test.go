package desktop

import (
	"spark-sharkode/Session"
	"strings"
	"testing"
)

type fakeClip struct {
	seq   uint32
	value string
}

func (c *fakeClip) sequence() uint32       { return c.seq }
func (c *fakeClip) write(text string) bool { c.seq++; c.value = text; return true }
func (c *fakeClip) read() (string, bool)   { return c.value, true }
func TestClipboardMutualAndSessionBound(t *testing.T) {
	system := &fakeClip{1, "old"}
	hub := clipHub{system: system}
	a, b := &session.Link{}, &session.Link{}
	if !hub.enable(a) || hub.enable(b) {
		t.Fatal("multiple owners")
	}
	defer hub.disable(a)
	hub.receive(a, "unexpected")
	if system.value != "old" || !hub.peer(a, true) || hub.next(a) != "" {
		t.Fatal("pre-consent content")
	}
	system.write("中文 test")
	if hub.next(a) != "中文 test" || hub.next(a) != "" {
		t.Fatal("outbound")
	}
	hub.receive(a, "remote")
	if system.value != "remote" || hub.next(a) != "" {
		t.Fatal("echo")
	}
	for _, bad := range []string{"", "a\x00b", strings.Repeat("z", maxClipText+1), "spark-sharkode://private"} {
		hub.receive(a, bad)
		if system.value != "remote" {
			t.Fatal("invalid clipboard update")
		}
	}
	hub.receive(b, "wrong")
	hub.disable(a)
	hub.receive(a, "late")
	if system.value != "remote" {
		t.Fatal("cross-session clipboard")
	}
}
