package main

import (
	"strings"
	"testing"

	"spark-sharkode/Update"
)

func TestReleasePlan(t *testing.T) {
	const url = "https://desk.example.org:8443/"
	for _, tc := range []struct {
		args          []string
		address, want string
	}{
		{[]string{"-version", "1.2.3"}, url, "version=1.2.3\nandroid_version=1.2.3\nandroid_code=1002003"},
		{[]string{"-version", "1.2.3", "-android-version", "2.8.14", "-notes", "更新\n上限内"}, url, "version=1.2.3\nandroid_version=2.8.14\nandroid_code=2008014"},
		{[]string{"-version", "1.2.3\nanother=1"}, url, ""},
		{[]string{"-android-version", "2.1000.0"}, url, ""},
		{[]string{"-android-version", "1.02.3"}, url, ""},
		{[]string{"-notes", strings.Repeat("a", update.MaxNotes+1)}, url, ""},
		{nil, url + "\nversion=1.2.3", ""},
		{nil, "", ""},
		{nil, "https://-desk.example.org", ""},
	} {
		t.Setenv(relayKey, tc.address)
		var out strings.Builder
		err := plan(tc.args, &out)
		if tc.want == "" {
			if err == nil || out.Len() != 0 {
				t.Error("invalid input produced a plan", out.String())
			}
		} else if err != nil || out.String() != tc.want+"\norigin=https://desk.example.org:8443\n" {
			t.Errorf("got %s err %v", out.String(), err)
		}
	}
}
