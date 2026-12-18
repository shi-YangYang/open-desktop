package main

import (
	"context"
	"errors"
	"spark-sharkode/Session"
	"strconv"
	"time"
)

const fullHDEdge = 1920

type stillProfile struct {
	edge      float64
	automatic bool
	quality   int
	cache     *pixelCache
}

func jpegProfile(mode string) stillProfile {
	switch mode {
	case "relay-low":
		return stillProfile{edge: fullHDEdge, quality: 48}
	case "relay-auto":
		return stillProfile{edge: fullHDEdge, quality: 58}
	default:
		return stillProfile{edge: fullHDEdge, quality: 65}
	}
}

type capturePlan struct {
	mode    string
	bitrate int
}

// Filter before encoding, not after: AVC delta frames must keep their references.
func relayFilter(fps int) string {
	return "format=yuv420p,mpdecimate=hi=0:lo=0:frac=0:max=" + strconv.Itoa(fps-1) + ",format=nv12"
}

func mode(l *session.Link) string {
	if l.Direct() {
		return "direct"
	}
	if l.Bitrate() < 2_000_000 {
		return "relay-low"
	}
	return "relay-auto"
}
func (h *host) stream(ctx context.Context, l *session.Link, epoch, target string) error {
	d, ok := h.desktop.(videoDesktop)
	for ok && ctx.Err() == nil && tuning(ctx).Codec != "jpeg" && d.videoReady() {
		quality := mode(l)
		// A native helper cannot change rate without restarting its GOP.
		// Snapshot the same negotiated budget as the WebCodecs path.
		plan := capturePlan{mode: quality, bitrate: l.Bitrate()}
		reconfigure := false
		var failure error
		_ = d.runVideo(ctx, target, plan, func(sc screenContext, data []byte, sets [][]byte) error {
			if ctx.Err() != nil {
				return context.Canceled
			}
			if rate := l.Bitrate(); mode(l) != quality || rate < plan.bitrate*3/4 || rate > plan.bitrate*3/2 {
				reconfigure = true
				return context.Canceled
			}
			failure = h.publish(l, epoch, target, "avc", sc, data, sets)
			return failure
		})
		if failure != nil {
			return failure
		}
		if !reconfigure {
			break
		}
	}
	// Use the bundled WebView2 encoder on a stock install. Never download
	// binaries or stall sharing when AVC, acceleration or the UI is absent.
	return h.streamPixels(ctx, l, epoch, target)
}

func (h *host) streamPixels(ctx context.Context, l *session.Link, epoch, target string) error {
	t := tuning(ctx)
	var pixels pixelCache
	var sent, lastKey time.Time
	var retry time.Time
	var priorMode string
	var avc bool
	if h.codec != nil {
		defer h.codec.reset()
	}
	for ctx.Err() == nil {
		start := time.Now()
		quality := mode(l)
		fps := t.fps(captureFPS(quality, avc), avc)
		delay := time.Second / time.Duration(fps)
		if l.WantsFrame() {
			profile := t.profile(quality)
			profile.cache = &pixels
			data, sc, _, err := h.desktop.captureWindow(target, profile)
			if err != nil {
				return err
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if len(data) == 0 {
				return errors.New("画面为空。")
			}
			key := l.NeedsKeyframe() || quality != priorMode
			changed := pixels.changed || len(pixels.bgra) == 0
			// A fresh context is needed for the five-second input window.
			if changed || key || time.Since(sent) >= 2*time.Second {
				codec := "jpeg"
				var sets [][]byte
				if len(pixels.bgra) > 0 {
					if t.Codec != "jpeg" && h.codec != nil && !start.Before(retry) && pixels.width >= 16 && pixels.height >= 16 {
						wantKey := !avc || key || time.Since(lastKey) >= time.Second
						data, sets, err = h.codec.encode(ctx, &pixels, t.fps(captureFPS(quality, true), true), t.rate(l.Bitrate()), wantKey)
						if err == nil {
							codec = "avc"
							if len(sets) > 0 {
								lastKey = time.Now()
							}
						} else {
							retry = time.Now().Add(15 * time.Second)
							if err == errNoEncoder {
								retry = time.Now().Add(2 * time.Second)
							}
						}
					}
					if ctx.Err() != nil {
						return ctx.Err()
					}
					if codec == "jpeg" {
						data, err = pixels.jpeg(profile.quality)
						if err != nil {
							return err
						}
					}
				}
				avc = codec == "avc"
				if err = h.publish(l, epoch, target, codec, sc, data, sets); err != nil {
					return err
				}
				sent = time.Now()
				priorMode = quality
			} else if time.Since(sent) > 400*time.Millisecond {
				delay = max(delay, 100*time.Millisecond)
			}
		} else {
			delay = 16 * time.Millisecond
		}
		// Capture and encoding are part of, not additional to, the frame period.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(max(2*time.Millisecond, delay-time.Since(start))):
		}
	}
	return ctx.Err()
}

// Leave headroom for capture, pacing and display jitter. A slow ACK should
// change compression first, not keep resizing the decoder during a scroll.
func captureFPS(quality string, avc bool) int {
	if !avc {
		// JPEG is a compatibility path. It also obeys the byte window.
		return 30
	}
	switch quality {
	case "direct":
		return 60
	case "relay-low":
		return 36
	default:
		return 48
	}
}
