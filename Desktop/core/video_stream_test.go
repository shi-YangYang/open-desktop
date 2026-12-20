package desktop

import (
	"bytes"
	"io"
	"os"
	"testing"
)

func TestVideoFLV(t *testing.T) {
	b, e := os.ReadFile("testdata/avc.flv")
	if e != nil {
		t.Fatal(e)
	}
	frames, key := 0, 0
	e = decodeFLV(bytes.NewReader(b), func(data []byte, sets [][]byte) error {
		frames++
		if len(sets) > 0 {
			key++
			if sets[0][0]&31 != 7 || sets[1][0]&31 != 8 {
				t.Fatal("missing SPS/PPS")
			}
		}
		return nil
	})
	if e != io.EOF || frames != 5 || key != 2 {
		t.Fatal(e, frames, key)
	}
	if e = decodeFLV(bytes.NewReader(b[:14]), func([]byte, [][]byte) error { return nil }); e == nil {
		t.Fatal("invalid tag")
	}
}
