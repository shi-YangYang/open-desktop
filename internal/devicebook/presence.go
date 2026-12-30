package devicebook

import (
	"encoding/json"
	"errors"
)

// Only saved records participate in the history protocol. Every poll still
// includes a fresh, complete list of bindings, shares and pending requests.
const HistoryHeader = "X-Open-Desktop-History"

type Record struct {
	Note
	BookKey string `json:"bookKey"`
	Host    string `json:"host"`
	Self    bool   `json:"self,omitempty"`
}

type History struct {
	Tag     string   `json:"historyTag"`
	Records []Record `json:"records,omitempty"`
}

type Presence[T any] struct {
	Rows []T `json:"rows"`
	History
}

// Old relays and responses without a history section are complete arrays.
// Never confuse a missing live list with an authoritative empty one.
func (p *Presence[T]) UnmarshalJSON(data []byte) error {
	if data[0] == '[' {
		p.History = History{}
		return json.Unmarshal(data, &p.Rows)
	}
	type wire Presence[T]
	var next wire
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}
	if next.Rows == nil || next.Tag == "" || len(next.Records) > Limit {
		return errors.New("incomplete device directory")
	}
	*p = Presence[T](next)
	return nil
}

func (h *History) Restore(previous History) bool {
	if h.Tag == "" || len(h.Records) != 0 {
		return true
	}
	if h.Tag != previous.Tag || len(previous.Records) == 0 {
		return false
	}
	h.Records = previous.Records
	return true
}
