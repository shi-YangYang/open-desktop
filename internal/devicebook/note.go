// Package devicebook is the display-only part of the device directory.
// A note never carries a grant, login, pairing password or role proof.
package devicebook

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Opt in because older clients reject unbound history rows.
const Header = "X-Open-Desktop-Device-Book"

// Five installations with up to 16 bindings each, plus account history.
const Limit = 96

type Labels struct {
	Alias    string `json:"alias,omitempty"`
	Group    string `json:"group,omitempty"`
	Favorite bool   `json:"favorite,omitempty"`
}

type Note struct {
	Labels
	LastConnected int64 `json:"lastConnected,omitempty"`
}

type Edit struct {
	Labels
	Key    string  `json:"bookKey,omitempty"`
	Before *Labels `json:"before,omitempty"`
	Remove bool    `json:"remove,omitempty"`
}

type Request struct {
	Edit
	ID     string `json:"id,omitempty"`     // binding, requires a separate role proof
	Number string `json:"number,omitempty"` // currently visible account share
	// Only a confirmed migration of an old binding can carry a local time.
	ImportAt *int64 `json:"importAt,omitempty"`
}

// GroupEdit addresses an entire account group, including offline computers.
// Members is the set shown when the editor opened, not a list of grants.
type GroupEdit struct {
	From    string   `json:"from"`
	To      string   `json:"to"`
	Mode    string   `json:"mode"`
	Members []string `json:"members"`
}

func (e *GroupEdit) Normalize() bool {
	e.From, e.To = strings.TrimSpace(e.From), strings.TrimSpace(e.To)
	if len(e.Members) == 0 || len(e.Members) > Limit || e.From == "" || e.From == e.To ||
		!valid(e.From, 12) || !valid(e.To, 12) {
		return false
	}
	if e.To == "" {
		return e.Mode == "dissolve"
	}
	return e.Mode == "rename" || e.Mode == "merge"
}

func valid(s string, limit int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit &&
		!strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) })
}

func (l *Labels) Normalize() bool {
	l.Alias, l.Group = strings.TrimSpace(l.Alias), strings.TrimSpace(l.Group)
	return valid(l.Alias, 24) && valid(l.Group, 12)
}

// Only change fields the user actually edited. A concurrent change to the
// same field requires a refresh, unless this is an idempotent retry.
func (e Edit) Merge(current Labels) (Labels, bool) {
	if e.Before == nil {
		return e.Labels, true
	}
	old := *e.Before
	if e.Alias == old.Alias {
		e.Alias = current.Alias
	} else if current.Alias != old.Alias && current.Alias != e.Alias {
		return current, false
	}
	if e.Group == old.Group {
		e.Group = current.Group
	} else if current.Group != old.Group && current.Group != e.Group {
		return current, false
	}
	if e.Favorite == old.Favorite {
		e.Favorite = current.Favorite
	}
	return e.Labels, true
}
