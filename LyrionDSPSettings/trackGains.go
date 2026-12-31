package LyrionDSPSettings

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// TrackGains is a track's ReplayGain as LMS knows it. A nil gain or peak means there is none;
// 0 is a real gain of 0 dB.
type TrackGains struct {
	TrackGain  *float64 // dB
	TrackPeak  *float64 // fraction of full scale
	AlbumGain  *float64 // dB
	AlbumPeak  *float64 // fraction of full scale
	AlbumMatch bool     // plays beside another track of the same album
	Spotify    bool     // already normalised by Spotify, use the player's Spotify gain
}

// parseTrackGains reads the value of --replaygain, see displayUsage for the format.
func parseTrackGains(value string) (*TrackGains, error) {
	if value == "spotify" {
		return &TrackGains{Spotify: true}, nil
	}
	fields := strings.Split(value, ":")
	if len(fields) != 5 {
		return nil, fmt.Errorf("%q: expected track:trackpeak:album:albumpeak:match", value)
	}
	if fields[4] != "0" && fields[4] != "1" {
		return nil, fmt.Errorf("%q: match must be 0 or 1", value)
	}
	gains := &TrackGains{AlbumMatch: fields[4] == "1"}
	for i, target := range []**float64{&gains.TrackGain, &gains.TrackPeak, &gains.AlbumGain, &gains.AlbumPeak} {
		if fields[i] == "" {
			continue
		}
		number, err := strconv.ParseFloat(fields[i], 64)
		if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
			return nil, fmt.Errorf("%q: %q is not a number", value, fields[i])
		}
		*target = &number
	}
	return gains, nil
}
