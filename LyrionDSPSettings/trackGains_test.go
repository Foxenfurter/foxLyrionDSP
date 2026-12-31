package LyrionDSPSettings

import "testing"

func TestParseTrackGains(t *testing.T) {
	g, err := parseTrackGains("-7.02:0.98::0:1")
	if err != nil {
		t.Fatal(err)
	}
	if g.TrackGain == nil || *g.TrackGain != -7.02 || g.TrackPeak == nil || *g.TrackPeak != 0.98 {
		t.Errorf("track gain/peak wrong: %+v", g)
	}
	if g.AlbumGain != nil {
		t.Error("empty field must be nil")
	}
	if g.AlbumPeak == nil || *g.AlbumPeak != 0 {
		t.Error("0 is a value, not missing")
	}
	if !g.AlbumMatch || g.Spotify {
		t.Errorf("flags wrong: %+v", g)
	}
	if g, err := parseTrackGains("spotify"); err != nil || !g.Spotify {
		t.Errorf("spotify: %+v %v", g, err)
	}
	for _, bad := range []string{"", "1:2:3:4", "1:2:3:4:5", "x::::0", "NaN::::0", "Inf::::1", "1:2:3:4:"} {
		if _, err := parseTrackGains(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
