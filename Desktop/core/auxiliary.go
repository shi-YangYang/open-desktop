package desktop

import (
	"encoding/json"
	"runtime"

	"spark-sharkode/Session"
)

type shareOptions struct {
	Reconnect bool   `json:"reconnect"`
	Clipboard bool   `json:"clipboard"`
	Files     bool   `json:"files"`
	Sound     bool   `json:"sound"`
	Virtual   string `json:"virtual"`
}
type auxiliary struct {
	Type       string `json:"type"`
	BindDevice *bool  `json:"bindDevice"`
	Clipboard  bool   `json:"clipboard"`
	Enabled    bool   `json:"enabled"`
	Text       string `json:"text"`
}

func parseAux(body string) auxiliary {
	var m auxiliary
	if json.Unmarshal([]byte(body), &m) != nil {
		return auxiliary{}
	}
	return m
}
func sendAux(l *session.Link, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return l.Send("aux", string(b), nil)
}
func (h *host) capabilities(l *session.Link) object {
	keyboard := "physical"
	if runtime.GOOS == "darwin" {
		keyboard = "chord"
	}
	return object{
		"type": "hello", "bindDevice": h.options.Reconnect, "readOnly": !h.allowsControl(l),
		"virtual": h.options.Virtual != "", "suspend": true, "pauseOnLock": true, "keyboard": keyboard, "tune": true,
		"sound": h.audio != nil && h.audio.allowed(l), "clipboard": h.clip != nil && h.clip.enabled(l),
	}
}
func (h *host) handleAux(l *session.Link, body string) {
	msg := parseAux(body)
	switch msg.Type {
	case "sound":
		if h.audio != nil {
			h.audio.request(l, msg.Enabled)
		}
	case "tune":
		var t videoTuning
		if json.Unmarshal([]byte(body), &t) == nil && t.valid() {
			h.tuning = t
			_ = sendAux(l, object{"type": "tuned"})
		}
	case "file":
		if h.side != nil && h.options.Files {
			h.side.deliver(l, body)
		}
	case "clipState":
		enabled := h.clip != nil && h.clip.peer(l, msg.Enabled)
		_ = sendAux(l, object{"type": "clipState", "enabled": enabled})
	case "clipText":
		if h.clip != nil {
			h.clip.receive(l, msg.Text)
		}
	}
}
