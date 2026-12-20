//go:build linux && !android

package desktop

import (
	"context"
	"encoding/binary"
	"io"
	"os/exec"
)

// Capture only the default playback monitor, never a fallback microphone.
// PipeWire's PulseAudio compatibility server exposes the same monitor.
func ubuntuAudio(ctx context.Context, ready func(), send func([]byte)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/parec", "--device=@DEFAULT_MONITOR@", "--raw", "--format=s16le", "--rate=16000", "--channels=1", "--latency-msec=40")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	defer func() { cancel(); cmd.Wait() }()
	var pcm [1280]byte
	for {
		if _, err = io.ReadFull(stdout, pcm[:]); err != nil {
			return err
		}
		if ready != nil {
			ready()
			ready = nil
		}
		packet := make([]byte, len(pcm)/2)
		for i := range packet {
			sample := int16(binary.LittleEndian.Uint16(pcm[2*i:]))
			packet[i] = compand(float64(sample) / 32768)
		}
		send(packet)
	}
}
