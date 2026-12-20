package desktop

import (
	"context"
	"math"
	"slices"
)

// Capture settings are immutable for a selection. Start a fresh stream and
// reference chain after acknowledging changes; never drop arbitrary AVC deltas.
type videoTuning struct {
	Quality string `json:"quality"`
	FPS     int    `json:"fps"`
	Edge    int    `json:"edge"`
	Codec   string `json:"codec"`
}
type tuneKey struct{}

func tuning(ctx context.Context) videoTuning {
	t, _ := ctx.Value(tuneKey{}).(videoTuning)
	return t
}
func (t videoTuning) valid() bool {
	return slices.Contains([]string{"auto", "smooth", "hd", "original"}, t.Quality) &&
		slices.Contains([]int{0, 10, 15, 24, 30, 60}, t.FPS) &&
		slices.Contains([]int{0, 960, 1280, 1600, 1920, 2560, 3840}, t.Edge) &&
		(t.Codec == "auto" || t.Codec == "jpeg")
}
func (t videoTuning) profile(mode string) stillProfile {
	base := jpegProfile(mode)
	base.automatic = t.Edge == 0 && (t.Quality == "" || t.Quality == "auto")
	switch t.Quality {
	case "smooth":
		base.quality, base.edge = 48, 960
	case "hd":
		base.quality, base.edge = 78, 1920
	case "original":
		base.quality, base.edge = 87, 3840
	}
	if t.Edge > 0 {
		base.edge = float64(t.Edge)
	}
	return base
}

// Both the native helper and GDI must select the same pixels. A long-edge
// cap alone turns a 2560x1080 desktop into 1920x810. Preserve its short
// edge up to 1080, never upscale and retain the 4K safety limits.
func (p stillProfile) dimensions(width, height int) (int, int) {
	if width <= 0 || height <= 0 {
		return 0, 0
	}
	long, short := float64(max(width, height)), float64(min(width, height))
	scale := p.edge / long
	if p.automatic {
		scale = min(3840/long, max(scale, 1080/short))
	}
	scale = min(1, scale, math.Sqrt((3840*2160)/(long*short)))
	// Avoid losing two scanlines to rounding a mathematically integral
	// product just below a whole pixel before chroma alignment.
	return int(float64(width)*scale + 1e-7), int(float64(height)*scale + 1e-7)
}

func (t videoTuning) rate(bps int) int {
	switch t.Quality {
	case "smooth":
		return max(400000, bps*2/3)
	case "hd":
		return min(8000000, bps*2)
	case "original":
		return min(16000000, bps*3)
	}
	return bps
}
func (t videoTuning) fps(base int, avc bool) int {
	if t.FPS == 0 {
		return base
	}
	if !avc {
		return min(t.FPS, base)
	}
	return t.FPS
}
