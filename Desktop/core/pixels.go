package desktop

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
)

// A cache belongs to exactly one selection. The GDI worker never retains
// foreign memory, nor does it allocate or compress a repeated desktop.
type pixelCache struct {
	rows          rowDelta
	width, height int
	changed       bool
	bgra          []byte
	still         []byte
	quality       int
	rgba          *image.RGBA
}

func (p *pixelCache) update(bgra []byte, w, h int) {
	p.rows.patch = p.rows.patch[:0]
	p.changed = p.width != w || p.height != h || !bytes.Equal(p.bgra, bgra)
	if !p.changed {
		return
	}
	if p.rows.ref != 0 && w == p.width && h == p.height && len(bgra) == len(p.bgra) {
		start, end := p.rows.prepare(p.bgra, bgra, w, h)
		copy(p.bgra[start:end], bgra[start:end])
	} else {
		p.bgra = append(p.bgra[:0], bgra...)
	}
	p.rows.ref = 0
	p.width, p.height = w, h
	p.still = nil
}

// A static desktop still needs the occasional refresh or keyframe. Reuse
// the encoder's acknowledged scanlines instead of resending all BGRA pixels.
func (p *pixelCache) encoderInput(ref uint32) ([]byte, bool) {
	if ref == 0 {
		return p.bgra, false
	}
	if !p.changed && ref == p.rows.ref && p.height > 0 && p.height < 32768 {
		return p.rows.repeat(p.height), true
	}
	if p.rows.base == ref && len(p.rows.patch) != 0 {
		return p.rows.patch, true
	}
	return p.bgra, false
}

func (p *pixelCache) jpeg(quality int) ([]byte, error) {
	if p.quality == quality && p.still != nil {
		return p.still, nil
	}
	if p.rgba == nil || p.rgba.Rect.Dx() != p.width || p.rgba.Rect.Dy() != p.height {
		p.rgba = image.NewRGBA(image.Rect(0, 0, p.width, p.height))
	}
	dst := p.rgba.Pix
	for i := 0; i < len(p.bgra); i += 4 {
		src := p.bgra[i : i+4]
		dst[i], dst[i+1], dst[i+2], dst[i+3] = src[2], src[1], src[0], 255
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, p.rgba, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	if out.Len() > 1400000 {
		return nil, errors.New("画面过大，请降低分辨率。")
	}
	p.quality, p.still = quality, out.Bytes()
	return p.still, nil
}
