package video

import "testing"

func TestProfiles(t *testing.T) {
	var p Profile
	if got := p.Resolve(true, true); got != (Profile{Codec: "h264", Speed: "ultrafast", CRF: 26, Edge: 960}) {
		t.Fatal(got)
	}
	if got := p.Resolve(true, false); got != (Profile{Codec: "h264", Speed: "veryfast", CRF: 23, Edge: 1920}) {
		t.Fatal(got)
	}
	if got := p.Resolve(false, true); got.Edge != 0 || got.Codec != "h264" {
		t.Fatal(got)
	}
	for _, invalid := range []Profile{{Codec: "other"}, {Edge: 321}, {Edge: 5000}, {Speed: "slow"}, {CRF: 36}, {Kbps: -1}} {
		if invalid.Validate() == nil {
			t.Errorf("accepted %+v", invalid)
		}
	}
}
