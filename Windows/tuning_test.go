package main

import "testing"

func TestCaptureSettings(t *testing.T) {
	v := videoTuning{"hd", 24, 1600, "auto"}
	if !v.valid() || v.profile("direct").edge != 1600 || v.profile("relay-auto").quality != 78 || v.rate(550000) != 1100000 || v.fps(30, true) != 24 || v.fps(10, false) != 10 {
		t.Fatal("profile not applied")
	}
	for _, wrong := range []videoTuning{{"hd", -1, 0, "auto"}, {"raw", 0, 0, "auto"}, {"hd", 24, 16000, "jpeg"}, {"hd", 24, 1280, "invalid"}} {
		if wrong.valid() {
			t.Fatal(wrong)
		}
	}
}
