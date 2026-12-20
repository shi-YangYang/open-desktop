package desktop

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

// The optional native encoder cannot change rate without restarting.
// Cross the relay-low threshold in place unless the actual rate change
// also warrants a new GOP. A route switch is always independent.
func (p capturePlan) needsRestart(direct bool, rate int) bool {
	return direct != (p.mode == "direct") || rate <= p.bitrate*3/4 || rate > p.bitrate*3/2
}

// Filter before encoding, not after: AVC delta frames must keep their references.
func relayFilter(fps int) string {
	return "format=yuv420p,mpdecimate=hi=0:lo=0:frac=0:max=" + strconv.Itoa(fps-1) + ",format=nv12"
}

func mode(l *session.Link) string {
	if l.Direct() {
		return "direct"
	}
	if l.Bitrate() < 1_500_000 {
		return "relay-low"
	}
	return "relay-auto"
}
func (h *host) stream(ctx context.Context, l *session.Link, epoch, target string) error {
	if native, ok := h.desktop.(selectionStream); ok {
		return native.streamSelection(ctx, l, target, func(codec string, sc screenContext, data []byte, sets [][]byte) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return h.publish(l, epoch, target, codec, sc, data, sets)
		})
	}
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
			if plan.needsRestart(l.Direct(), l.Bitrate()) {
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
	source, ok := h.desktop.(pixelSource)
	if !ok {
		return errors.New("没有可用的屏幕来源。")
	}
	t := tuning(ctx)
	var pixels pixelCache
	var sent, lastKey time.Time
	var pace frameClock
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
		if l.WaitForFrame(40) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			start = time.Now()
			profile := t.profile(quality)
			profile.cache = &pixels
			data, sc, _, err := source.captureWindow(target, profile)
			if err != nil {
				return err
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if len(data) == 0 {
				return errors.New("画面为空。")
			}
			key := l.NeedsKeyframe() || (quality == "direct") != (priorMode == "direct")
			changed := pixels.changed || len(pixels.bgra) == 0
			// A fresh context is needed for the five-second input window.
			if changed || key || time.Since(sent) >= 2*time.Second {
				codec := "jpeg"
				var sets [][]byte
				if len(pixels.bgra) > 0 {
					if t.Codec != "jpeg" && h.codec != nil && !start.Before(retry) && pixels.width >= 16 && pixels.height >= 16 {
						wantKey := !avc || key || time.Since(lastKey) >= gopDuration(quality)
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
			// A timeout has already spent this tick. Suspended/closed
			// links may return immediately; never spin on either.
			if wait := 16*time.Millisecond - time.Since(start); wait > 0 {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(wait):
				}
			}
			continue
		}
		wake := pace.advance(start, delay, t.FPS == 0 && avc && delay < 40*time.Millisecond)
		if !wake.After(time.Now()) {
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Until(wake)):
		}
	}
	return ctx.Err()
}

// Use an absolute clock. Recover ordinary timer and keyframe jitter over
// several intervals, but never pay off a long stall with a burst of frames.
type frameClock struct {
	next   time.Time
	period time.Duration
}

func (p *frameClock) advance(start time.Time, period time.Duration, catchUp bool) time.Time {
	if p.period != period || !catchUp || start.Sub(p.next) > 4*period {
		p.next = start
		p.period = period
	}
	p.next = p.next.Add(period)
	floor := start.Add(period * 4 / 5)
	if p.next.Before(floor) {
		return floor
	}
	return p.next
}

func gopDuration(mode string) time.Duration {
	if mode == "direct" {
		return time.Second
	}
	// WSS is ordered. Loss of decoder state requests a fresh IDR
	// immediately via NeedsKeyframe; periodic insurance can be sparse.
	return 90 * time.Second
}

// A slow ACK should change compression first, not keep resizing the decoder.
func captureFPS(quality string, avc bool) int {
	if !avc {
		// JPEG is a compatibility path. It also obeys the byte window.
		return 30
	}
	if quality == "relay-auto" || quality == "relay-low" {
		// Leave twelve slots of headroom for jitter at a 60 Hz viewer. Static
		// captures are still skipped before encoding. A requested cap
		// replaces this value, including an explicit 60 FPS selection.
		return 72
	}
	return 60
}
