package desktop

import (
	"bytes"
	"encoding/binary"
	"image/jpeg"
	"testing"
)

func TestWebCodecConversion(t *testing.T) {
	src := []byte{0, 0, 0, 1, 103, 66, 0, 31, 0, 0, 1, 104, 4, 0, 0, 0, 1, 101, 10, 9, 0, 0, 1, 6, 2}
	data, sets, err := parseAnnexB(src, true)
	if err != nil || len(sets) != 2 || !bytes.Equal(sets[0], []byte{103, 66, 0, 31}) || !bytes.Equal(sets[1], []byte{104, 4}) || len(data) != 13 || binary.BigEndian.Uint32(data) != 3 || data[4] != 101 {
		t.Fatal(data, sets, err)
	}
	for _, bad := range [][]byte{{1}, {0, 0, 1}, {0, 0, 1, 101, 33}, {0, 0, 1, 1, 5}, src[:13]} {
		if _, _, e := parseAnnexB(bad, true); e == nil {
			t.Fatal("bad sync", bad)
		}
	}
	if _, sets, e := parseAnnexB([]byte{0, 0, 1, 1, 5}, false); e != nil || sets != nil {
		t.Fatal(e)
	}
}

func TestPixelCacheSkipsStaticAndUpdatesQuality(t *testing.T) {
	var p pixelCache
	pix := make([]byte, 320*200*4)
	for i := 2; i < len(pix); i += 4 {
		pix[i] = 255
	}
	p.update(pix, 320, 200)
	a, err := p.jpeg(65)
	if err != nil || !p.changed {
		t.Fatal(err)
	}
	image, err := jpeg.Decode(bytes.NewReader(a))
	if err != nil {
		t.Fatal(err)
	}
	r, _, b, _ := image.At(20, 20).RGBA()
	if r < b {
		t.Fatal("BGRA channel order")
	}
	p.update(pix, 320, 200)
	b2, _ := p.jpeg(65)
	if p.changed || &a[0] != &b2[0] {
		t.Fatal("encoded static desktop")
	}
	c, _ := p.jpeg(41)
	if bytes.Equal(a, c) {
		t.Fatal("quality not applied")
	}
	pix[len(pix)-3] = 1
	p.update(pix, 320, 200)
	if !p.changed || p.still != nil {
		t.Fatal("missed change")
	}
	p.update(pix, 200, 320)
	if !p.changed {
		t.Fatal("missed rotation")
	}
}

func BenchmarkStillDesktop(b *testing.B) {
	pix := make([]byte, 1280*720*4)
	for i := range pix {
		pix[i] = byte(i / 128)
	}
	for _, reuse := range []bool{false, true} {
		name := "reencode"
		if reuse {
			name = "cached"
		}
		b.Run(name, func(b *testing.B) {
			var p pixelCache
			p.update(pix, 1280, 720)
			_, _ = p.jpeg(58)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if !reuse {
					p = pixelCache{}
				}
				p.update(pix, 1280, 720)
				if _, e := p.jpeg(58); e != nil {
					b.Fatal(e)
				}
			}
		})
	}
}
