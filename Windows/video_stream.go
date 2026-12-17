package main

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"time"
)

type videoDesktop interface {
	videoReady() bool
	runVideo(context.Context, string, func(screenContext, []byte, [][]byte) error) error
}

var invalidVideo = errors.New("invalid AVC stream")

// Read bounded FLV tags, which preserve codec configuration and access-unit
// boundaries even if the desktop stops changing immediately after a frame.
func decodeFLV(r io.Reader, push func([]byte, [][]byte) error) error {
	take := func(n int) ([]byte, error) { b := make([]byte, n); _, e := io.ReadFull(r, b); return b, e }
	h, e := take(13)
	if e != nil {
		return e
	}
	if string(h[:3]) != "FLV" || binary.BigEndian.Uint32(h[5:9]) != 9 {
		return invalidVideo
	}
	var sets [][]byte
	for {
		h, e = take(11)
		if e != nil {
			return e
		}
		size := int(h[1])<<16 | int(h[2])<<8 | int(h[3])
		if size > 1500000 {
			return invalidVideo
		}
		b, e := take(size + 4)
		if e != nil {
			return e
		}
		if binary.BigEndian.Uint32(b[size:]) != uint32(size+11) {
			return invalidVideo
		}
		b = b[:size]
		if h[0] != 9 {
			continue
		}
		if len(b) < 5 || b[0]&15 != 7 {
			return invalidVideo
		}
		data := b[5:]
		switch b[1] {
		case 0:
			if len(data) < 8 || data[0] != 1 || data[4]&3 != 3 {
				return invalidVideo
			}
			n := int(data[5] & 31)
			data = data[6:]
			sets = nil
			for group := 0; group < 2; group++ {
				if group == 1 {
					if len(data) < 1 {
						return invalidVideo
					}
					n = int(data[0])
					data = data[1:]
				}
				if n < 1 || n > 31 {
					return invalidVideo
				}
				for i := 0; i < n; i++ {
					if len(data) < 2 {
						return invalidVideo
					}
					k := int(binary.BigEndian.Uint16(data))
					data = data[2:]
					if k < 1 || k > len(data) {
						return invalidVideo
					}
					sets = append(sets, data[:k])
					data = data[k:]
				}
			}
		case 1:
			if len(sets) < 2 || len(data) < 5 {
				return invalidVideo
			}
			idr := false
			for rest := data; len(rest) > 0; {
				if len(rest) < 4 {
					return invalidVideo
				}
				k := int(binary.BigEndian.Uint32(rest))
				if k < 1 || k > len(rest)-4 {
					return invalidVideo
				}
				idr = idr || rest[4]&31 == 5
				rest = rest[4+k:]
			}
			var key [][]byte
			// A muxer flag alone is not sufficient to resume a broken AVC chain.
			if idr {
				key = sets
			}
			if e = push(data, key); e != nil {
				return e
			}
		case 2:
			return io.EOF
		default:
			return invalidVideo
		}
	}
}

var sampleClock = time.Now()

type qualityKey struct{}

func videoProfile(ctx context.Context) (int, string) {
	switch ctx.Value(qualityKey{}) {
	case "direct-fast":
		return 960, "2200k"
	case "relay-auto":
		return 1280, "1050k"
	case "relay-low":
		return 960, "550k"
	case "smooth":
		return 1280, "1650k"
	case "hd":
		return 2560, "8000k"
	case "original":
		return 4096, "16000k"
	default:
		return 1600, "3500k"
	}
}

// Shared with the synthetic Media Foundation acceptance check. Capture
// inputs are deliberately separate from the encoder and muxer arguments.
func videoEncoderArgs(relay, compat, fast bool, rate string) []string {
	var args []string
	gop := "30"
	if !relay {
		gop = "15"
		if compat {
			gop = "8"
		}
	}
	if fast {
		gop = "12"
	}
	if relay {
		args = append(args, "-force_key_frames", "expr:if(isnan(prev_forced_t),1,gte(t-prev_forced_t,1))")
	} else {
		// Limit by elapsed capture time as well as frames. A 15-frame
		// GOP can last over a second when capture slows down. Keep the
		// existing 60/30 fps cadence, no extra frames on a quiet desktop.
		interval := "0.249"
		if fast {
			interval = "0.199"
		}
		expr := "expr:if(isnan(prev_forced_t),1,gte(t-prev_forced_t,if(lt(n_forced,3),0.199," + interval + ")))"
		args = append(args, "-force_key_frames", expr)
	}
	return append(args, "-an", "-c:v", "h264_mf", "-bf", "0", "-g", gop, "-b:v", rate, "-flush_packets", "1", "-flvflags", "no_duration_filesize", "-f", "flv", "pipe:1")
}
