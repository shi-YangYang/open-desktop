package session

import (
	"encoding/json"
	"errors"

	"spark-sharkode/Session/devicepolicy"
)

var errRestricted = errors.New("管理员未允许此项操作")

// Allows is a ceiling only: no feature may be started on its authority alone.
func (l *Link) Allows(feature string) bool {
	if l.grant.Rights != nil {
		return l.grant.Rights.Allows(feature)
	}
	return devicepolicy.Default().Allows(feature)
}

// Reject duplicate (including case-aliased) discriminators: a decoder on
// another platform may otherwise dispatch the same data as a different type.
type featureType string

func (f *featureType) UnmarshalJSON(raw []byte) error {
	var s string
	if *f != "" || json.Unmarshal(raw, &s) != nil || s == "" {
		return badPacket
	}
	*f = featureType(s)
	return nil
}

func (l *Link) permitted(kind, body string) bool {
	if l.grant.Rights == nil {
		return true
	}
	switch kind {
	case "action":
		return l.Allows("control")
	case "aux":
		var m struct{ Type featureType }
		if json.Unmarshal([]byte(body), &m) != nil {
			return false
		}
		switch m.Type {
		case "hello", "share", "tune", "tuned":
			return true
		case "clipText", "clipState":
			return l.Allows("clipboard")
		case "file":
			return l.Allows("files")
		case "audio", "sound":
			return l.Allows("sound")
		}
		return false
	}
	return true
}
