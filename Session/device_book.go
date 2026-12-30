package session

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"time"

	"spark-sharkode/internal/devicebook"
	"spark-sharkode/internal/paircode"
)

// Only standalone relays use the old installation-local book. It does not
// identify an owner, so never display it as a signed-in user's private data.
type deviceNote = devicebook.Note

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

func (a *Account) EditDevice(id, alias, group string, favorite bool) error {
	return a.editDevice(id, devicebook.Edit{Labels: devicebook.Labels{Alias: alias, Group: group, Favorite: favorite}}, false)
}

// The editor supplies its initial labels, not credentials or timestamps.
func (a *Account) EditDeviceNote(id, raw string) error {
	var input struct {
		devicebook.Edit
		ImportLocal bool `json:"importLocal"`
	}
	if json.Unmarshal([]byte(raw), &input) != nil || input.Before == nil {
		return errors.New("无效的设备设置")
	}
	return a.editDevice(id, input.Edit, input.ImportLocal)
}

// A group only exists in the signed-in account's address book. Do not
// translate it into a series of individual edits on the device vault.
func (a *Account) EditDeviceGroup(raw string) error {
	var edit devicebook.GroupEdit
	if json.Unmarshal([]byte(raw), &edit) != nil || !edit.Normalize() {
		return errors.New("分组名限 12 个字符，请检查分组设置")
	}
	d, err := a.directory()
	if err != nil {
		return err
	}
	if d.token == "" {
		return loginRequired
	}
	if err := enroll(d.ctx, d.endpoint, "device-group", "", d.token, edit, nil); err != nil {
		return err
	}
	return d.ctx.Err()
}

func (a *Account) editDevice(id string, edit devicebook.Edit, migrate bool) error {
	if !edit.Normalize() || (edit.Before != nil && !edit.Before.Normalize()) {
		return errors.New("备注名限 24 个字符，分组限 12 个字符，请勿使用控制字符")
	}
	a.op.Lock()
	d, err := a.directoryLocked()
	if err != nil {
		a.op.Unlock()
		return err
	}
	if d.token == "" {
		defer a.op.Unlock()
		if edit.Key != "" || edit.Remove || migrate {
			return noDevice
		}
		if _, err := d.lookup(id); err != nil {
			return err
		}
		book := a.bookLocked(d.endpoint)
		if book == nil {
			return noteUnavailable
		}
		note := book.notes[id]
		note.Labels = edit.Labels
		return a.setNoteLocked(book, id, note)
	}
	var old deviceNote
	if migrate {
		if book := a.bookLocked(d.endpoint); book != nil {
			old = book.notes[id]
		}
	}
	a.op.Unlock()
	if edit.Before != nil && !isLoginToken(edit.Key) {
		return errors.New("请先升级中转服务以同步设备设置")
	}
	req := devicebook.Request{Edit: edit}
	var token string
	switch {
	case strings.HasPrefix(id, "note:"):
		if !isLoginToken(edit.Key) || id != "note:"+edit.Key {
			return noDevice
		}
	case strings.HasPrefix(id, "share:"):
		req.Number = strings.TrimPrefix(id, "share:")
		if !isLoginToken(edit.Key) || !paircode.Number(req.Number) {
			return noDevice
		}
	default:
		v, err := d.lookup(id)
		if err != nil {
			return err
		}
		req.ID, token = v.ID, v.Token
	}
	if migrate {
		if req.ID == "" || old == (deviceNote{}) || !old.Normalize() {
			return noDevice
		}
		req.Labels, req.ImportAt = old.Labels, &old.LastConnected
	}
	// Network latency must not block sign-out, binding or presence.
	if err := enroll(d.ctx, d.endpoint, "device-note", token, d.token, req, nil); err != nil {
		return err
	}
	if d.ctx.Err() != nil {
		return loginRequired
	}
	if migrate {
		a.op.Lock()
		defer a.op.Unlock()
		if d.ctx.Err() == nil && a.book.key == "devices-notes-"+loginKey(d.endpoint) && a.book.notes[id] == old {
			_ = a.setNoteLocked(&a.book, id, deviceNote{})
		}
	}
	return nil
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
