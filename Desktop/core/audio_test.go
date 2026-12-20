package desktop

import (
	"math"
	"testing"
)

func TestLoopbackRateAndSignal(t *testing.T) {
	if compand(0) != 255 || compand(-1) != 0 || compand(1) != 128 {
		t.Fatal("incorrect signal range")
	}
	for _, rate := range []int{44100, 48000, 96000} {
		d := downmix{rate: rate}
		packets := 0
		for i := range rate {
			d.sample(math.Sin(float64(i)*440*2*math.Pi/float64(rate))*0.7, func(block []byte) {
				if len(block) != 640 {
					t.Fatal("packet size")
				}
				packets++
				var sum float64
				for _, value := range block {
					v := int(^value)
					decoded := (((v&15)*8 + 132) << ((v >> 4) & 7)) - 132
					sum += float64(decoded * decoded)
				}
				rms := math.Sqrt(sum/640) / 32768
				if rms < 0.45 || rms > 0.55 {
					t.Fatal("signal distortion", rms)
				}
			})
		}
		if packets != 25 {
			t.Fatal(rate, packets)
		}
	}
}
