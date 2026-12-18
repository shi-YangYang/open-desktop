package session

import (
	"context"
	"encoding/json"
	"time"
)

// Metadata only; a report failure never stalls input or a media stream.
// No events are emitted for a relay without an administrative audit trail.
func (l *Link) recordUsage(kind, body string) {
	if !l.grant.Audit {
		return
	}
	var bit uint32
	var feature string
	switch kind {
	case "action":
		bit, feature = 1, "control"
	case "aux":
		var m struct{ Type, Op string }
		if json.Unmarshal([]byte(body), &m) != nil {
			return
		}
		switch m.Type {
		case "clipText":
			bit, feature = 2, "clipboard"
		case "audio":
			bit, feature = 4, "sound"
		case "file":
			switch m.Op {
			case "offer":
				bit, feature = 8, "file-offer"
			case "verified":
				bit, feature = 16, "file-verified"
			}
		}
	}
	if bit == 0 || l.reported.Load()&bit != 0 || l.reported.Or(bit)&bit != 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(l.ctx, 3*time.Second)
		defer cancel()
		_ = l.post(ctx, "activity", map[string]string{"device": l.grant.Device, "feature": feature}, nil)
	}()
}
