package session

import (
	"spark-sharkode/Session/devicepolicy"
	"testing"
)

func TestPolicyChecksBothTransports(t *testing.T) {
	l := &Link{grant: grant{Rights: &devicepolicy.Rights{Enabled: true}}}
	c := &connection{owner: l}
	for _, event := range []Event{
		{Kind: "action", Body: "{}"},
		{Kind: "aux", Body: `{"type":"clipText"}`},
		{Kind: "aux", Body: `{"type":"audio"}`},
		{Kind: "aux", Body: `{"type":"file","Type":"hello"}`},
		{Kind: "aux", Body: `{"type":"new-extension"}`},
	} {
		if l.permitted(event.Kind, event.Body) {
			t.Fatal("forbidden outgoing event", event)
		}
		// A forbidden incoming action must return before needing any live transport.
		for _, direct := range []bool{true, false} {
			if err := c.handle(&event, direct); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !l.permitted("aux", `{"type":"tune"}`) || !l.permitted("select", "") || !l.permitted("frame", "") {
		t.Fatal("read-only video blocked")
	}
}
