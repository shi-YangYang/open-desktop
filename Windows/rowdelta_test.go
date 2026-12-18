package main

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
	next := append(bytes.Clone(previous[3*stride:]), previous[:3*stride]...)
	next[7*stride+41] ^= 1
	p.update(next, w, h)
	data := p.rows.patch
	if len(data) != 4+h*2+stride || p.rows.base != 42 || binary.BigEndian.Uint32(data) != 42 || p.rows.ref != 0 {
		t.Fatal("expected one literal row after scrolling", len(data))
	}
	restored := make([]byte, 0, len(previous))
	raw := data[4+h*2:]
	for i := range h {
		row := int(binary.BigEndian.Uint16(data[4+2*i:]))
		if row == 0xffff {
			restored = append(restored, raw[:stride]...)
			raw = raw[stride:]
		} else {
			restored = append(restored, previous[row*stride:(row+1)*stride]...)
		}
	}
	if !bytes.Equal(next, restored) || len(raw) > 0 {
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
