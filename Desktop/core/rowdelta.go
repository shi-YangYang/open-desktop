package desktop

import (
	"bytes"
	"encoding/binary"
	"hash/maphash"
)

// Reduce loopback copies before WebCodecs. This format never crosses the
// network. A row index refers only to a byte-for-byte match in the last
// picture acknowledged by this local encoder. With the high bit set,
// overwrite a horizontal span after copying the row. 0xffff is literal.
type rowDelta struct {
	ref, base uint32
	index     map[uint64]uint16
	from, to  int
	seed      maphash.Seed
	patch     []byte
}

func (r *rowDelta) repeat(height int) []byte {
	size := 4 + 2*height
	if cap(r.patch) < size {
		r.patch = make([]byte, 0, max(size, 16<<10))
	}
	data := r.patch[:size]
	binary.BigEndian.PutUint32(data, r.ref)
	for y := range height {
		binary.BigEndian.PutUint16(data[4+2*y:], uint16(y))
	}
	return data
}

func (r *rowDelta) indexRows(previous []byte, stride, start, end int) {
	height := len(previous) / stride
	r.from, r.to = start, end
	if r.index == nil {
		r.seed = maphash.MakeSeed()
		r.index = make(map[uint64]uint16, height)
	} else {
		clear(r.index)
	}
	for y := 0; y < height; y++ {
		sample := previous[y*stride+start : y*stride+end]
		r.index[maphash.Bytes(r.seed, sample)] = uint16(y)
	}
}

func (r *rowDelta) matchRow(previous, row []byte, left, right int) (uint16, bool) {
	stride := len(row)
	if r.to == 0 {
		// Cursor and text edits rarely need a scroll index. For wider
		// changes sample where the pixels actually differ.
		if right-left <= stride/4 {
			return 0, false
		}
		r.indexRows(previous, stride, left, min(left+128, right))
	}
	for {
		i, ok := r.index[maphash.Bytes(r.seed, row[r.from:r.to])]
		if !ok {
			return 0, false
		}
		src := int(i) * stride
		if bytes.Equal(previous[src:src+stride], row) {
			return i, true
		}
		// Matching margins can hide different contents. Fall back to
		// the full index once; always verify the entire row.
		if r.to-r.from == stride {
			return 0, false
		}
		r.indexRows(previous, stride, 0, stride)
	}
}

// Return the band that must be copied into the owned cache. Keep the previous
// image intact until every scroll reference has been resolved.
func (r *rowDelta) prepare(previous, current []byte, width, height int) (int, int) {
	stride := width * 4
	if width < 16 || width > 65535 || height < 16 || height >= 32768 || len(previous) != len(current) || len(current) != stride*height || len(current) > 16<<20 {
		return 0, len(current)
	}
	r.base = r.ref
	limit := min(3<<20, len(previous)/2)
	start := 4 + height*2
	if cap(r.patch) < start {
		// Most updates fit in a few KiB. Grow once if an actual patch
		// needs more, including when a busy frame falls back to raw.
		r.patch = make([]byte, 0, min(limit, max(start, 16<<10)))
	}
	data := r.patch[:start]
	binary.BigEndian.PutUint32(data, r.base)
	shift, first, end := 0, height, 0
	r.from, r.to = 0, 0
	for y := 0; y < height; y++ {
		row := current[y*stride : (y+1)*stride]
		at := uint16(y)
		predicted := y + shift
		if predicted < 0 || predicted >= height {
			predicted = y
		}
		base := previous[predicted*stride : (predicted+1)*stride]
		switch {
		case bytes.Equal(base, row):
			at = uint16(predicted)
		case predicted != y && bytes.Equal(previous[y*stride:(y+1)*stride], row):
			// Stationary content need not reset the scroll prediction.
		default:
			left, right := changedRange(base, row)
			if i, ok := r.matchRow(previous, row, left, right); ok {
				at, shift = i, int(i)-y
				break
			}
			needed := len(data) + 4 + right - left
			if needed > limit {
				return 0, len(current)
			}
			if needed > cap(data) {
				r.patch = make([]byte, 0, limit)
				data = append(r.patch, data...)
			}
			at = 0xffff
			if right-left < stride {
				at = 0x8000 | uint16(predicted)
				data = binary.BigEndian.AppendUint16(data, uint16(left/4))
				data = binary.BigEndian.AppendUint16(data, uint16((right-left)/4))
			}
			data = append(data, row[left:right]...)
		}
		if at != uint16(y) {
			first, end = min(first, y), y+1
		}
		binary.BigEndian.PutUint16(data[4+2*y:], at)
	}
	r.patch = data
	return min(first, end) * stride, end * stride
}

// Skip identical ends in cache-line steps. A window or an insertion
// caret moving across a row need not resend the panels on both sides.
func changedRange(base, row []byte) (int, int) {
	left, right := 0, len(row)
	const step = 128
	for left+step <= right && bytes.Equal(base[left:left+step], row[left:left+step]) {
		left += step
	}
	for right-step >= left && bytes.Equal(base[right-step:right], row[right-step:right]) {
		right -= step
	}
	// Tighten the two boundary blocks to whole pixels for sparse edits.
	// Don't spend per-pixel work on full rows or scrolling content.
	if right-left <= len(row)/4 {
		for left < right && bytes.Equal(base[left:left+4], row[left:left+4]) {
			left += 4
		}
		for right > left && bytes.Equal(base[right-4:right], row[right-4:right]) {
			right -= 4
		}
	}
	return left, right
}
