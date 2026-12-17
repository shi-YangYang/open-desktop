package peer

import (
	"encoding/json"
	w "github.com/pion/webrtc/v4"
	"net/netip"
	"testing"
)

func TestConnectionProgress(t *testing.T) {
	_, viewer, _ := openingPair(t)
	var rows map[string]progressRow
	raw := viewer.ConnectionProgress()
	if json.Unmarshal([]byte(raw), &rows) != nil {
		t.Fatal(raw)
	}
	for _, row := range rows {
		if row.Phase == 4 && row.MS > 0 {
			return
		}
	}
	t.Fatalf("missing selected RTT %s", raw)
}
func TestConnectionKinds(t *testing.T) {
	r := &routeNet{overlay: map[netip.Addr]bool{netip.MustParseAddr("100.68.0.3"): true}}
	if r.pathKind(w.ICECandidateStats{IP: "100.68.0.4", CandidateType: w.ICECandidateTypeHost}, w.ICECandidateStats{IP: "100.95.2.1", CandidateType: w.ICECandidateTypeHost}) == "mesh" {
		t.Fatal("misidentified carrier NAT")
	}
	for _, v := range [][3]string{{"10.1.0.1", "192.168.1.3", "lan"}, {"100.68.0.3", "100.95.2.1", "mesh"}, {"2001:db8::1", "2001:db8::2", "v6"}, {"192.168.1.1", "192.0.2.4", "v4"}} {
		a := w.ICECandidateStats{IP: v[0], CandidateType: w.ICECandidateTypeHost}
		b := w.ICECandidateStats{IP: v[1], CandidateType: w.ICECandidateTypeHost}
		if r.pathKind(a, b) != v[2] {
			t.Fatal(v[2])
		}
	}
}
