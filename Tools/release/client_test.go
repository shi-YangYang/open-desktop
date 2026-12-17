package main

import (
	"strings"
	"testing"
)

func TestBuildRelay(t *testing.T) {
	for _, c := range []struct {
		in, want string
		bad      bool
	}{
		{"# comment\nSPARK_SHARKODE_KEY=not-for-the-client\n", "", false},
		{"export " + relayKey + " = \"https://relay.example.org:8443/\"  # edge\r\n", "https://relay.example.org:8443", false},
		{relayKey + "='https://[::1]:443'", "https://[::1]:443", false},
		{relayKey + "=https://127.0.0.1:8443", "https://127.0.0.1:8443", false},
		{relayKey + "=https://relay-1.example.org", "https://relay-1.example.org", false},
		{relayKey + "=https://desk..example.org", "", true},
		{relayKey + "=https://-desk.example.org", "", true},
		{relayKey + "=https://desk-.example.org", "", true},
		{relayKey + "=https://" + strings.Repeat("a", 64) + ".example.org", "", true},
		{relayKey + "=https://[not-an-ip]:8443", "", true},
		{relayKey + "=https://192.168.0.999", "", true},
		{relayKey + "=https://desk.example.org:80:443", "", true},
		{relayKey + "=http://desk.example.org", "", true},
		{relayKey + "=https://user:pass@desk.example.org", "", true},
		{relayKey + "=https://desk.example.org/key?x=1", "", true},
		{relayKey + "=https://desk.example.org -X=bad", "", true},
		{relayKey + "=https://desk.example.org:90000", "", true},
		{relayKey + "=$(some-command)", "", true},
		{relayKey + "=https://a\n" + relayKey + "=https://b", "", true},
	} {
		got, err := readRelay(strings.NewReader(c.in))
		if got != c.want || (err != nil) != c.bad {
			t.Errorf("%q: got %q, err %v", c.in, got, err)
		}
	}
	t.Chdir(t.TempDir())
	if _, err := relayFlag(false); err == nil {
		t.Error("unconfigured release accepted")
	}
	if flag, err := relayFlag(true); flag != "" || err != nil {
		t.Error("unconfigured development should allow manual selection")
	}
}
