package session

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Local to this installation and relay. A binding ID, unlike a rotating
// device number or a display name, cannot be reused by another computer.
type deviceNote struct {
	Alias         string `json:"alias,omitempty"`
	Group         string `json:"group,omitempty"`
	Favorite      bool   `json:"favorite,omitempty"`
	LastConnected int64  `json:"lastConnected,omitempty"`
}

type deviceBook struct {
	key   string
	notes map[string]deviceNote
}

var noteUnavailable = errors.New("无法保存设备设置，请检查本机安全存储")

// Callers hold op. Keep credentials in their original, separate vault item.
// Replace the map on writes so an outstanding presence call can read its
// snapshot without extra locks or a keychain lookup on every refresh.
func (a *Account) bookLocked(server string) *deviceBook {
	key := "devices-notes-" + loginKey(server)
	if a.book.key != key {
		notes := make(map[string]deviceNote)
		if raw := a.store.ReadLogin(key); raw != "" {
			if json.Unmarshal([]byte(raw), &notes) != nil || notes == nil {
				return nil
			}
		}
		a.book = deviceBook{key, notes}
	}
	return &a.book
}

func (a *Account) setNoteLocked(book *deviceBook, id string, note deviceNote) error {
	if book.notes[id] == note {
		return nil
	}
	next := maps.Clone(book.notes)
	if note == (deviceNote{}) {
		delete(next, id)
	} else {
		next[id] = note
	}
	return a.saveBookLocked(book, next)
}

func (a *Account) saveBookLocked(book *deviceBook, next map[string]deviceNote) error {
	value := ""
	if len(next) > 0 {
		raw, err := json.Marshal(next)
		if err != nil || len(raw) > 7600 {
			return noteUnavailable
		}
		value = string(raw)
	}
	a.store.WriteLogin(book.key, value)
	if a.store.ReadLogin(book.key) != value {
		return noteUnavailable
	}
	book.notes = next
	return nil
}

func validLabel(text string, limit int) bool {
	return utf8.ValidString(text) && utf8.RuneCountInString(text) <= limit &&
		!strings.ContainsFunc(text, func(r rune) bool { return !unicode.IsPrint(r) })
}

// EditDevice never changes the remote name, permissions or login. In
// particular, temporary same-account discoveries have no editable record.
func (a *Account) EditDevice(id, alias, group string, favorite bool) error {
	alias, group = strings.TrimSpace(alias), strings.TrimSpace(group)
	if !validLabel(alias, 24) || !validLabel(group, 12) {
		return errors.New("备注名限 24 个字符，分组限 12 个字符，请勿使用控制字符")
	}
	a.op.Lock()
	defer a.op.Unlock()
	d, err := a.directoryLocked()
	if err != nil {
		return err
	}
	if _, err = d.lookup(id); err != nil {
		return err
	}
	book := a.bookLocked(d.endpoint)
	if book == nil {
		return noteUnavailable
	}
	note := book.notes[id]
	note.Alias, note.Group, note.Favorite = alias, group, favorite
	return a.setNoteLocked(book, id, note)
}

// Called once on a successful authenticated connection, never on an attempt,
// a presence poll or a transport retry. Don't delay the first frame on disk IO.
func (a *Account) rememberConnection(ctx context.Context, id string, at time.Time) {
	a.op.Lock()
	defer a.op.Unlock()
	if ctx.Err() != nil {
		return
	}
	d, err := a.directoryLocked()
	if err != nil || d.ctx != ctx {
		return
	}
	if _, err := d.lookup(id); err != nil {
		return
	}
	book := a.bookLocked(d.endpoint)
	if book == nil {
		return
	}
	note := book.notes[id]
	if at.Unix() <= note.LastConnected {
		return
	}
	note.LastConnected = at.Unix()
	_ = a.setNoteLocked(book, id, note)
}
