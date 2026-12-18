package main

import (
	"context"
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
