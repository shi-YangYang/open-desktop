package main

import (
	"bytes"
	"context"
	"errors"
	"spark-sharkode/Session"
	"strconv"
	"time"
)

type stillProfile struct {
	edge    float64
	quality int
}

func jpegProfile(mode string) stillProfile {
	switch mode {
	case "relay-low":
		return stillProfile{960, 48}
	case "relay-auto":
		return stillProfile{1280, 58}
	default:
		return stillProfile{1800, 65}
	}
}

type relayCaptureKey struct{}
type pacedVideoKey struct{}

// Filter before encoding, not after: AVC delta frames must keep their references.
func relayFilter(fps int) string {
	return "format=yuv420p,mpdecimate=hi=0:lo=0:frac=0:max=" + strconv.Itoa(fps-1) + ",format=nv12"
}

func mode(l *session.Link) string {
	if l.Direct() {
		return "direct"
	}
	if l.Bitrate() < 800000 {
		return "relay-low"
	}
	return "relay-auto"
}
func (h *host) stream(ctx context.Context, l *session.Link, epoch, target string) error {
	d, ok := h.desktop.(videoDesktop)
	for ok && ctx.Err() == nil && d.videoReady() {
		quality := mode(l)
		video := context.WithValue(ctx, qualityKey{}, quality)
		if quality != "direct" {
			video = context.WithValue(video, relayCaptureKey{}, true)
			video = context.WithValue(video, pacedVideoKey{}, true)
		}
		reconfigure := false
		var failure error
		_ = d.runVideo(video, target, func(sc screenContext, data []byte, sets [][]byte) error {
			if ctx.Err() != nil {
				return context.Canceled
			}
			if mode(l) != quality {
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
	// The upstream distribution does not include the signed encoder helper.
	// A missing or failed helper should not leave the viewer with a black screen.
	var prior []byte
	var last time.Time
	for ctx.Err() == nil {
		if l.WantsFrame() {
			data, sc, _, err := h.desktop.captureWindow(target, jpegProfile(mode(l)))
			if err != nil {
				return err
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if len(data) == 0 {
				return errors.New("画面为空。")
			}
			if !bytes.Equal(prior, data) || time.Since(last) >= 2*time.Second || l.NeedsKeyframe() {
				if err = h.publish(l, epoch, target, "jpeg", sc, data, nil); err != nil {
					return err
				}
				prior = data
				last = time.Now()
			}
		}
		delay := 200 * time.Millisecond
		if l.Direct() {
			delay = 100 * time.Millisecond
		} else if l.Bitrate() < 800000 {
			delay = 350 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
	return ctx.Err()
}
