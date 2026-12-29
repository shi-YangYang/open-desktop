package desktop

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestLocalScanlinesDependOnlyOnTheLastAcceptedImage(t *testing.T) {
	const w, h = 320, 180
	const stride = 4 * w
	previous := make([]byte, stride*h)
	for i := range previous {
		previous[i] = byte(i / stride)
	}
	var p pixelCache
	p.update(previous, w, h)
	if len(p.rows.patch) != 0 {
		t.Fatal("first picture was a patch")
	}
	p.rows.ref = 42
	p.update(previous, w, h)
	if p.changed || p.rows.ref != 42 {
		t.Fatal("static capture lost reference")
	}
	repeat, patch := p.encoderInput(42)
	if !patch || len(repeat) != 4+h*2 || binary.BigEndian.Uint32(repeat) != 42 {
		t.Fatal("static refresh resent the entire screen")
	}
	for y := range h {
		if binary.BigEndian.Uint16(repeat[4+2*y:]) != uint16(y) {
			t.Fatal("static refresh referenced the wrong row")
		}
	}
	if data, ok := p.encoderInput(43); ok || !bytes.Equal(data, previous) {
		t.Fatal("encoder restart must use raw pixels")
	}
	next := append(bytes.Clone(previous[3*stride:]), previous[:3*stride]...)
	next[7*stride+41] ^= 1
	next[14*stride-1] ^= 1
	for i := 17 * stride; i < 18*stride; i++ {
		next[i] = 255
	}
	p.update(next, w, h)
	data := p.rows.patch
	if len(data) != 4+h*2+stride+2*(4+4) || p.rows.base != 42 || binary.BigEndian.Uint32(data) != 42 || p.rows.ref != 0 {
		t.Fatal("expected two short patches and one literal row after scrolling", len(data))
	}
	restored := make([]byte, 0, len(previous))
	raw := data[4+h*2:]
	for i := range h {
		row := int(binary.BigEndian.Uint16(data[4+2*i:]))
		if row == 0xffff {
			restored = append(restored, raw[:stride]...)
			raw = raw[stride:]
		} else {
			idx := row & 0x7fff
			restored = append(restored, previous[idx*stride:(idx+1)*stride]...)
			if row&0x8000 != 0 {
				left := int(binary.BigEndian.Uint16(raw)) * 4
				size := int(binary.BigEndian.Uint16(raw[2:])) * 4
				copy(restored[i*stride+left:], raw[4:4+size])
				raw = raw[4+size:]
			}
		}
	}
	if !bytes.Equal(next, restored) || !bytes.Equal(next, p.bgra) || len(raw) > 0 {
		t.Fatal("changed pixel lost")
	}
	// No encode acknowledgment. The next image must be independent.
	p.update(previous, w, h)
	if len(p.rows.patch) != 0 {
		t.Fatal("patch after dropped local picture")
	}
	p.rows.ref = 43
	p.update(previous, h, w)
	if len(p.rows.patch) != 0 {
		t.Fatal("reference survived rotation")
	}
	p.rows.ref = 44
	p.update(bytes.Repeat([]byte{255}, len(previous)), h, w)
	if len(p.rows.patch) != 0 {
		t.Fatal("expensive partial update instead of raw fallback")
	}
}

func TestLocalTextUpdatesKeepAnOwnedReference(t *testing.T) {
	const w, h = 1024, 64
	frame := make([]byte, w*h*4)
	var p pixelCache
	p.update(frame, w, h)
	for _, row := range []int{h - 1, 0, h / 2} {
		p.rows.ref++
		frame[(row*w+13)*4]++
		p.update(frame, w, h)
		if !p.changed || len(p.rows.patch) == 0 || !bytes.Equal(frame, p.bgra) || p.rows.index != nil {
			t.Fatal("missed a small change or indexed the entire screen", row)
		}
	}
	frame[0]++
	if frame[0] == p.bgra[0] {
		t.Fatal("retained the capture buffer")
	}
}

func TestScrollWithRepeatedRowPrefixes(t *testing.T) {
	const w, h = 400, 100
	const stride = 4 * w
	frame := make([]byte, h*stride)
	for y := range h {
		// The first block repeats on alternating rows; the tail is unique.
		frame[y*stride] = byte(y % 2)
		frame[(y+1)*stride-4] = byte(y)
	}
	var p pixelCache
	p.update(frame, w, h)
	p.rows.ref = 1
	moved := append(bytes.Clone(frame[stride:]), frame[:stride]...)
	p.update(moved, w, h)
	if !bytes.Equal(p.bgra, moved) || len(p.rows.patch) != 4+2*h {
		t.Fatal("repeated margins lost scroll references")
	}
	for y := range h {
		if row := binary.BigEndian.Uint16(p.rows.patch[4+2*y:]); int(row) != (y+1)%h {
			t.Fatalf("row %d pointed to %d", y, row)
		}
	}
}
