package desktop

import "testing"

func TestKeyboardMapping(t *testing.T) {
	for name, want := range map[string]mappedKey{
		"KeyZ": {90, false}, "a": {65, false}, "NumpadEnter": {13, true}, "Enter": {13, false}, "ControlRight": {163, true}, "F24": {135, false},
		"ArrowLeft": {37, true}, "NumpadDivide": {111, true}, "PageDown": {34, true}, "IntlBackslash": {226, false},
	} {
		if got, ok := mapKey(name); !ok || got != want {
			t.Fatal(name, got)
		}
	}
	if c, ok := keyChord("⌃|⇧|Esc"); !ok || len(c) != 3 || c[2].code != 27 {
		t.Fatal("chord")
	}
	for _, s := range []string{"", "F25", "⌘|⌃|a", "invalid|a", "⌃|⌥|Del"} {
		if _, ok := keyChord(s); ok {
			t.Fatal(s)
		}
	}
}
