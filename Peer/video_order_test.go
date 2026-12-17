package peer

import (
	"github.com/pion/rtp"
	"slices"
	"testing"
)

func TestVideoPacketOrder(t *testing.T) {
	for _, tc := range []struct{ in, want []uint16 }{
		{[]uint16{65534, 0, 65535, 0, 1}, []uint16{65534, 65535, 0, 1}},
		{[]uint16{10, 12, 13, 14, 15, 16, 17, 18, 19, 11}, []uint16{10, 12, 13, 14, 15, 16, 17, 18, 19}},
	} {
		var order videoPacketOrder
		var got []uint16
		for _, seq := range tc.in {
			order.accept(&rtp.Packet{Header: rtp.Header{SequenceNumber: seq}}, func(p *rtp.Packet) { got = append(got, p.SequenceNumber) })
		}
		if !slices.Equal(got, tc.want) {
			t.Fatalf("got %v, want %v", got, tc.want)
		}
	}
}

func TestFullQueueRetainsNewIDR(t *testing.T) {
	v := videoPath{packets: make(chan receivedVideo, 2)}
	for _, id := range []byte{1, 2} {
		v.enqueue(receivedVideo{data: []byte{id}}, false)
	}
	if v.enqueue(receivedVideo{data: []byte{3}}, false) {
		t.Fatal("accepted dependent frame into full queue")
	}
	if !v.enqueue(receivedVideo{data: []byte{4}}, true) || len(v.packets) != 1 || (<-v.packets).data[0] != 4 {
		t.Fatal("latest IDR did not replace stale queue")
	}
}

func TestIDRCannotBridgeInternalGap(t *testing.T) {
	for _, tc := range []struct {
		name           string
		missing, delta bool
	}{{"missing", true, false}, {"dependent", false, true}, {"complete", false, false}} {
		t.Run(tc.name, func(t *testing.T) {
			order := videoPacketOrder{started: true, next: 65534}
			var got []uint16
			send := func(seq uint16, b []byte, last bool) {
				order.accept(&rtp.Packet{Header: rtp.Header{SequenceNumber: seq, Timestamp: 8, Marker: last}, Payload: b}, func(p *rtp.Packet) { got = append(got, p.SequenceNumber) })
			}
			send(65535, append([]byte{6, 5, byte(len(tag))}, tag...), false)
			if tc.delta {
				send(1, []byte{0x41, 3}, true)
			} else {
				send(1, []byte{0x65, 3}, true)
			}
			if !tc.missing {
				send(0, []byte{7, 8}, false)
			}
			if tc.missing || tc.delta {
				if len(got) > 0 {
					t.Fatal("accepted incomplete IDR or delta", got)
				}
			} else if !slices.Equal(got, []uint16{65535, 0, 1}) {
				t.Fatal(got)
			}
		})
	}
}

func TestBurstRequestBoundary(t *testing.T) {
	o := videoPacketOrder{next: 65532}
	if len(o.missingBefore(4)) != 0 {
		t.Fatal("requested before first packet")
	}
	o.started = true
	o.pending = map[uint16]*rtp.Packet{0: {}, 1: {}}
	for _, seq := range []uint16{65531, 65532, 0, 1, 13, 32000} {
		if len(o.missingBefore(seq)) != 0 {
			t.Fatal("requested a duplicate, late or distant packet", seq)
		}
	}
	want := []uint16{65532, 65533, 65534, 65535, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}
	if got := o.missingBefore(12); !slices.Equal(got, want) {
		t.Fatal(got)
	}
}
