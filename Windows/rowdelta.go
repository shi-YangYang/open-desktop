package main

import (
	"bytes"
	"encoding/binary"
	"hash/maphash"
)

// Reduce loopback copies before WebCodecs. This format never crosses the
// network. A row index refers only to a byte-for-byte match in the last
// picture acknowledged by this local encoder. Other rows travel verbatim.
type rowDelta struct {
	ref, base uint32
	index     map[uint64]uint16
	seed      maphash.Seed
	patch     []byte
}

func (r *rowDelta) prepare(previous, current []byte, width, height int) {
	stride := width * 4
	if width < 16 || height < 16 || height >= 65535 || len(previous) != len(current) || len(current) != stride*height || len(current) > 16<<20 {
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
	for y := 0; y < height; y++ {
		row := current[y*stride : (y+1)*stride]
		at := uint16(y)
		if !bytes.Equal(previous[y*stride:(y+1)*stride], row) {
			i, ok := r.index[maphash.Bytes(r.seed, row)]
			src := int(i) * stride
			if ok && bytes.Equal(previous[src:src+stride], row) {
				at = i
			} else {
				if len(data)+stride > limit {
					return
				}
				at = 65535
				data = append(data, row...)
			}
		}
		binary.BigEndian.PutUint16(data[4+2*y:], at)
	}
	r.patch = data
}
