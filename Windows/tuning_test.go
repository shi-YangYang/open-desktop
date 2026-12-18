package main

import "testing"

func TestAutoFullHD(t *testing.T) {
	var auto videoTuning
	for _, mode := range []string{"relay-auto", "relay-low", "direct"} {
		profile := auto.profile(mode)
		for _, c := range [][4]int{
			{1920, 1080, 1920, 1080}, {2560, 1440, 1920, 1080}, {2160, 3840, 1080, 1920},
			{2560, 1080, 2560, 1080}, {3440, 1440, 2580, 1080}, {1280, 720, 1280, 720},
			{7680, 2160, 3840, 1080},
		} {
			if w, h := profile.dimensions(c[0], c[1]); w != c[2] || h != c[3] {
				t.Fatal("auto capture size", mode, c, w, h)
			}
		}
		for _, avc := range []bool{false, true} {
			if auto.fps(captureFPS(mode, avc), avc) < 30 {
				t.Fatal("auto cadence", mode, avc)
			}
		}
		if mode == "relay-auto" && captureFPS(mode, true) <= 30 {
			t.Fatal("no pacing headroom")
		}
		manual := videoTuning{Quality: "smooth", FPS: 15, Edge: 1280, Codec: "auto"}
		w, h := manual.profile(mode).dimensions(2560, 1080)
		if w != 1280 || h != 540 || manual.fps(captureFPS(mode, true), true) != 15 {
			t.Fatal("explicit choices must win", mode)
		}
	}
}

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
