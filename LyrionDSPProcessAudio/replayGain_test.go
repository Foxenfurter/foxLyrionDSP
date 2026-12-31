package LyrionDSPProcessAudio

import (
	"math"
	"testing"

	"github.com/Foxenfurter/foxLyrionDSP/LyrionDSPSettings"
)

func TestPickReplayGain(t *testing.T) {
	db := func(v float64) *float64 { return &v }
	peakCap := func(p float64) float64 { return -20 * math.Log10(p) }
	type gains = LyrionDSPSettings.TrackGains
	const fixed, spotify = -6.0, -4.0

	cases := []struct {
		name  string
		modes []int
		gains gains
		want  float64
	}{
		{"track and album, in album order", []int{0, 2, 3}, gains{TrackGain: db(-5), AlbumGain: db(-7), AlbumMatch: true}, -7},
		{"smart, not in album order", []int{0, 3}, gains{TrackGain: db(-5), AlbumGain: db(-7)}, -5},
		{"album only, not in album order", []int{2}, gains{TrackGain: db(-5), AlbumGain: db(-7)}, -7},
		{"track only ignores album", []int{1}, gains{TrackGain: db(-5), AlbumGain: db(-7), AlbumMatch: true}, -5},
		{"remote album without album gain", []int{0, 2, 3}, gains{TrackGain: db(-5), AlbumMatch: true}, fixed},
		{"track only, remote album without album gain", []int{1}, gains{TrackGain: db(-5), AlbumMatch: true}, -5},
		{"no album gain, no album context", []int{0, 1, 2, 3}, gains{TrackGain: db(-5)}, -5},
		{"no data", []int{0, 1, 2, 3}, gains{}, fixed},
		{"stray peak does not cap the fixed gain", []int{0, 1, 2, 3}, gains{TrackPeak: db(4)}, fixed},
		{"0 dB is a gain", []int{0, 1, 2, 3}, gains{TrackGain: db(0)}, 0},
		{"spotify", []int{0, 1, 2, 3}, gains{Spotify: true}, spotify},
		{"track capped by track peak", []int{1, 3}, gains{TrackGain: db(9), TrackPeak: db(0.5), AlbumGain: db(1), AlbumPeak: db(0.9)}, peakCap(0.5)},
		{"album capped by album peak", []int{2, 3}, gains{TrackPeak: db(0.1), AlbumGain: db(5), AlbumPeak: db(0.85), AlbumMatch: true}, peakCap(0.85)},
		{"album without peak capped by track peak", []int{2, 3}, gains{TrackPeak: db(0.8), AlbumGain: db(5), AlbumMatch: true}, peakCap(0.8)},
		{"cut is not raised", []int{1}, gains{TrackGain: db(-8), TrackPeak: db(0.5)}, -8},
		{"zero peak ignored", []int{1}, gains{TrackGain: db(4), TrackPeak: db(0)}, 4},
	}
	for _, c := range cases {
		for _, mode := range c.modes {
			config := LyrionDSPSettings.ReplayGainConfig{Enabled: true, Mode: mode, FixedGain: fixed, SpotifyGain: spotify}
			got, source := pickReplayGain(&c.gains, &config)
			if math.Abs(got-c.want) > 1e-9 {
				t.Errorf("mode %d, %s: got %.4f (%s), want %.4f", mode, c.name, got, source, c.want)
			}
		}
	}
}
