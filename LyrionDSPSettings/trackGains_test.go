package LyrionDSPSettings

import (
	"os"
	"testing"
)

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

// The URL is compared with the one LMS gives, so it must keep its case.
func TestTrackURLKeepsItsCase(t *testing.T) {
	saved := os.Args
	defer func() { os.Args = saved }()
	const url = "file:///Music/A%20B.flac?x=Y=Z"
	for _, flag := range [][]string{{"--trackURL=" + url}, {"--trackURL", url}} {
		os.Args = append([]string{"SqueezeDSP", "--Clientid=AA-BB"}, flag...)
		args, err := ReadArgs()
		if err != nil {
			t.Fatal(err)
		}
		if args.TrackURL != url || args.CleanClientID != "aa_bb" {
			t.Errorf("%v: URL %q, client %q", flag, args.TrackURL, args.CleanClientID)
		}
	}
}
