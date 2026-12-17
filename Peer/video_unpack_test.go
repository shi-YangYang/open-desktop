package peer

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"testing"
)

func BenchmarkUnpackVideoFrame(b *testing.B) {
	meta := bytes.Repeat([]byte("a"), 96)
	payload := append(append([]byte{}, tag...), []byte(base64.RawStdEncoding.EncodeToString(meta))...)
	sei := append([]byte{6, 5, byte(len(payload))}, payload...)
	nal := bytes.Repeat([]byte{1}, 8192)
	source := append(binary.BigEndian.AppendUint32(nil, uint32(len(sei))), sei...)
	source = append(binary.BigEndian.AppendUint32(source, uint32(len(nal))), nal...)
	scratch := make([]byte, len(source))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		copy(scratch, source)
		if data, _ := unpack(scratch); len(data) != 4+len(meta)+4+len(nal) {
			b.Fatal("invalid frame")
		}
	}
}
