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
	seed      maphash.Seed
	patch     []byte
}

func (r *rowDelta) prepare(previous, current []byte, width, height int) {
	stride := width * 4
	if width < 16 || width > 65535 || height < 16 || height >= 32768 || len(previous) != len(current) || len(current) != stride*height || len(current) > 16<<20 {
		return
	}
	if r.index == nil {
		r.seed = maphash.MakeSeed()
		r.index = make(map[uint64]uint16, height)
	} else {
		clear(r.index)
	}
	for y := 0; y < height; y++ {
		row := previous[y*stride : (y+1)*stride]
		r.index[maphash.Bytes(r.seed, row)] = uint16(y)
	}
	r.base = r.ref
	limit := min(3<<20, len(previous)/2)
	start := 4 + height*2
	if cap(r.patch) < limit {
		r.patch = make([]byte, 0, limit)
	}
	data := r.patch[:start]
	binary.BigEndian.PutUint32(data, r.base)
	shift := 0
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
			i, ok := r.index[maphash.Bytes(r.seed, row)]
			src := int(i) * stride
			if ok && bytes.Equal(previous[src:src+stride], row) {
				at, shift = i, int(i)-y
			} else {
				left, right := changedRange(base, row)
				if len(data)+4+right-left > limit {
					return
				}
				at = 0xffff
				if right-left < stride {
					at = 0x8000 | uint16(predicted)
					data = binary.BigEndian.AppendUint16(data, uint16(left/4))
					data = binary.BigEndian.AppendUint16(data, uint16((right-left)/4))
				}
				data = append(data, row[left:right]...)
			}
		}
		binary.BigEndian.PutUint16(data[4+2*y:], at)
	}
	r.patch = data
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
	return left, right
}
