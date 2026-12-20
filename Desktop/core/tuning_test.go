package desktop

import (
	"testing"
	"time"
)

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
		wantFPS := 72
		if mode == "direct" {
			wantFPS = 60
		}
		if captureFPS(mode, true) != wantFPS || captureFPS(mode, false) != 30 {
			t.Fatal("unexpected automatic AVC/JPEG cadence", mode)
		}
		cap60 := videoTuning{FPS: 60}
		if cap60.fps(captureFPS(mode, true), true) != 60 {
			t.Fatal("manual 60 Hz cap lost")
		}
		manual := videoTuning{Quality: "smooth", FPS: 15, Edge: 1280, Codec: "auto"}
		w, h := manual.profile(mode).dimensions(2560, 1080)
		if w != 1280 || h != 540 || manual.fps(captureFPS(mode, true), true) != 15 {
			t.Fatal("explicit choices must win", mode)
		}
	}
}

func TestNativeRelayRateHysteresis(t *testing.T) {
	p := capturePlan{mode: "relay-low", bitrate: 1_390_000}
	if p.needsRestart(false, 1_540_000) || !p.needsRestart(true, 1_540_000) || !p.needsRestart(false, 1_000_000) {
		t.Fatal("native restart must track route and substantial rate changes, not quality labels")
	}
}

func TestMotionClockDoesNotDriftOrBurst(t *testing.T) {
	var clock frameClock
	start := time.Unix(2, 0)
	step := time.Second / 60
	now := start
	for i := range 600 {
		next := clock.advance(now, step, true)
		if next.Before(now.Add(step * 4 / 5)) {
			t.Fatal("unbounded catch-up")
		}
		if i == 599 && next != start.Add(600*step) {
			t.Fatal("pacing slipped", next.Sub(start))
		}
		now = next.Add(600 * time.Microsecond)
		if i == 37 {
			now = now.Add(34 * time.Millisecond)
		}
	}
	// A real stall discards debt, and an explicit FPS cap is not exceeded.
	now = now.Add(time.Second)
	if clock.advance(now, step, true) != now.Add(step) {
		t.Fatal("old clock survived stall")
	}
	now = now.Add(step + time.Millisecond)
	if clock.advance(now, step, false) != now.Add(step) {
		t.Fatal("manual limit exceeded")
	}
	if gopDuration("relay-auto") <= gopDuration("direct") {
		t.Fatal("relay sync frames too frequent")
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
