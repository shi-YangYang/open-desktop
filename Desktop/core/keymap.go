package desktop

import (
	"strconv"
	"strings"
)

type mappedKey struct {
	code     uint16
	extended bool
}

func extendedKey(v uint16) bool {
	return v >= 33 && v <= 40 || v >= 44 && v <= 46 || v >= 91 && v <= 93 || v == 111 || v == 144 || v == 163 || v == 165 || v >= 166 && v <= 183
}

var virtualKeys = func() map[string]uint16 {
	m := map[string]uint16{
		"Backspace": 8, "⌫": 8, "Tab": 9, "Enter": 13, "↩": 13, "NumpadEnter": 13, "Pause": 19, "CapsLock": 20, "Escape": 27, "Esc": 27,
		"Space": 32, "space": 32, "PageUp": 33, "PageDown": 34, "End": 35, "Home": 36, "ArrowLeft": 37, "←": 37, "ArrowUp": 38, "↑": 38, "ArrowRight": 39, "→": 39, "ArrowDown": 40, "↓": 40,
		"PrintScreen": 44, "Insert": 45, "Delete": 46, "Del": 46, "MetaLeft": 91, "MetaRight": 92, "ContextMenu": 93,
		"NumpadMultiply": 106, "NumpadAdd": 107, "NumpadComma": 108, "NumpadSubtract": 109, "NumpadDecimal": 110, "NumpadDivide": 111, "NumpadEqual": 187,
		"NumLock": 144, "ScrollLock": 145, "ShiftLeft": 160, "ShiftRight": 161, "ControlLeft": 162, "ControlRight": 163, "AltLeft": 164, "AltRight": 165,
		"BrowserBack": 166, "BrowserForward": 167, "BrowserRefresh": 168, "BrowserStop": 169, "BrowserSearch": 170, "BrowserFavorites": 171, "BrowserHome": 172,
		"AudioVolumeMute": 173, "AudioVolumeDown": 174, "AudioVolumeUp": 175, "MediaTrackNext": 176, "MediaTrackPrevious": 177, "MediaStop": 178, "MediaPlayPause": 179,
		"Semicolon": 186, ";": 186, "Equal": 187, "=": 187, "Comma": 188, ",": 188, "Minus": 189, "-": 189, "Period": 190, ".": 190, "Slash": 191, "/": 191, "Backquote": 192, "`": 192,
		"BracketLeft": 219, "[": 219, "Backslash": 220, "\\": 220, "BracketRight": 221, "]": 221, "Quote": 222, "'": 222, "IntlBackslash": 226,
		"Convert": 28, "NonConvert": 29, "KanaMode": 21, "IntlYen": 220, "IntlRo": 226,
	}
	for i := range 26 {
		m["Key"+string(rune('A'+i))] = uint16(65 + i)
		m[string(rune('a'+i))] = uint16(65 + i)
	}
	for i := range 10 {
		k := strconv.Itoa(i)
		m["Numpad"+k] = uint16(96 + i)
		m["Digit"+k] = uint16(48 + i)
		m[k] = uint16(48 + i)
	}
	for i := range 24 {
		m["F"+strconv.Itoa(i+1)] = uint16(112 + i)
	}
	return m
}()

func mapKey(name string) (mappedKey, bool) {
	v, ok := virtualKeys[name]
	return mappedKey{v, extendedKey(v) || name == "NumpadEnter"}, ok
}
func keyChord(s string) ([]mappedKey, bool) {
	parts := strings.Split(s, "|")
	if len(parts) > 5 {
		return nil, false
	}
	key, ok := mapKey(parts[len(parts)-1])
	if !ok {
		return nil, false
	}
	var result []mappedKey
	seen := map[uint16]bool{}
	for _, name := range parts[:len(parts)-1] {
		code := map[string]uint16{"Win": 91, "⌘": 17, "⌃": 17, "⌥": 18, "⇧": 16}[name]
		if code == 0 || seen[code] {
			return nil, false
		}
		seen[code] = true
		result = append(result, mappedKey{code, extendedKey(code)})
	}
	if key.code == 46 && seen[17] && seen[18] {
		return nil, false
	}
	return append(result, key), true
}
