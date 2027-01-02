package LyrionDSPProcessAudio

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/Foxenfurter/foxAudioLib/foxStreamResampler"
)

// LMS runs one engine per track, and an engine cannot see what comes before or after it. The plugin
// says so in a small file per player, gapless_<client> in the temp folder (Gapless.pm):
//
//	continues=1     LMS streams this track straight after the last one; not a seek or a skip
//	prev=URL        the last track, as its engine was given it in --trackURL
//	follows=1       a track follows this one
//	this=, next=    rate:channels of each track as LMS knows them, 0 for not known
//
// At the start, the last track's saved state is used only if this track continues that one. At the
// end of the input the note is read again, as the playlist may have changed: if the next track can go
// on from this one the state is saved for it, otherwise every filter is played out to its end.
// Without a note (the engine run by hand, or an older plugin) the state is always saved, and is used
// until it expires.
type gaplessNote struct {
	ok                 bool // there was a note
	continues, follows bool
	prev               string
	this, next         trackFormat
}

type trackFormat struct{ rate, channels int }

// matches is true unless both are known and differ.
func (a trackFormat) matches(b trackFormat) bool {
	return (a.rate == 0 || b.rate == 0 || a.rate == b.rate) &&
		(a.channels == 0 || b.channels == 0 || a.channels == b.channels)
}

func parseTrackFormat(s string) (f trackFormat) {
	rate, channels, _ := strings.Cut(s, ":")
	f.rate, _ = strconv.Atoi(rate)
	f.channels, _ = strconv.Atoi(channels)
	return f
}

func readGaplessNote(path string) gaplessNote {
	text, err := os.ReadFile(path)
	if err != nil {
		return gaplessNote{}
	}
	n := gaplessNote{ok: true}
	for line := range strings.Lines(string(text)) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch key {
		case "continues":
			n.continues = value == "1"
		case "follows":
			n.follows = value == "1"
		case "prev":
			n.prev = value
		case "this":
			n.this = parseTrackFormat(value)
		case "next":
			n.next = parseTrackFormat(value)
		}
	}
	return n
}

type gaplessState struct {
	path           string
	note           gaplessNote        // as read at the start
	last           *DSPResidualsCache // the last track's state, nil unless this track continues from it
	resamplerTaken bool               // the resampler goes on from the last track
	dspTaken       bool               // so do the delay and the convolvers
	gains          []float64          // the last track's channel gains
	lead           [][]float64        // the last track's final samples, sent before this track's
	endOnce        sync.Once
	hold           bool // decided at the end of the input: save the state for the next track
}

// gaplessStart reads the note and, if this track continues the last one, takes its state.
// Call it once the decoder and the resampler are ready.
func (ap *AudioProcessor) gaplessStart() {
	g := &ap.gapless
	g.path = filepath.Join(ap.AppSettings.TempDataFolder, "gapless_"+ap.Args.CleanClientID)
	g.note = readGaplessNote(g.path)
	if !g.note.ok {
		return
	}
	last, err := ap.readDSPResiduals()
	os.Remove(ap.cachePath) // it is for this track or for none
	switch {
	case err != nil:
		ap.Logger.Debug(packageName + ": gapless: no state from the last track: " + err.Error())
	case ap.Config.Bypass || !g.note.continues || g.note.prev != last.TrackURL:
		ap.Logger.Debug(packageName + ": gapless: this track does not continue the saved one, starting afresh")
	default:
		ap.Logger.Debug(packageName + ": gapless: continuing from the last track")
		g.last = last
		ap.restoreResampler(last)
	}
}

// restoreResampler goes on from the last track's resampler. If this track is resampled another way, or
// not at all, the last track's resampler is made again to give up the samples it still holds.
func (ap *AudioProcessor) restoreResampler(cache *DSPResidualsCache) {
	g := &ap.gapless
	g.gains = cache.Gains
	if cache.Resampler == nil {
		return
	}
	if ap.Resampler != nil && ap.Resampler.SetState(cache.Resampler) == nil {
		g.resamplerTaken = true
		return
	}
	last, err := foxStreamResampler.FromState(cache.Resampler)
	if err != nil {
		ap.Logger.Debug(packageName + ": gapless: the last track's final samples are lost: " + err.Error())
		return
	}
	g.lead = last.Flush()
	ap.Logger.Debug(fmt.Sprintf("%s: gapless: the source rate changed, finishing the last track first: %d samples", packageName, len(g.lead[0])))
}

// canHold is true if the note says the next track can go on from this one: LMS gives both the same
// format, or the next one will be processed at the same rate.
func (ap *AudioProcessor) canHold(n gaplessNote) bool {
	if ap.Config.Bypass || !n.ok || !n.follows {
		return false
	}
	if n.next.matches(n.this) {
		return true
	}
	sameChannels := n.next.matches(trackFormat{channels: n.this.channels})
	return sameChannels && outputRate(n.next.rate, ap.Args.MaxSampleRate, ap.Args.OutputFormat, ap.Args.RateMode) == ap.ProcRate
}

// endHold decides, once, whether the state is kept for a next track. First called at the end of the input.
func (ap *AudioProcessor) endHold() bool {
	g := &ap.gapless
	g.endOnce.Do(func() {
		if !g.note.ok {
			g.hold = true
			return
		}
		n := readGaplessNote(g.path)
		g.hold = ap.canHold(n)
		ap.Logger.Debug(fmt.Sprintf("%s: gapless: end of input, follows %v, this %v, next %v: keeping the state for it %v",
			packageName, n.follows, n.this, n.next, g.hold))
	})
	return g.hold
}

// tailFrames is the silence that plays every filter out: the longest impulse, the channel delay, and
// 20 ms for the crossfeed to die away.
func (ap *AudioProcessor) tailFrames() int {
	impulse, delay := 0, 0
	for _, c := range ap.Convolvers {
		impulse = max(impulse, len(c.FilterImpulse))
	}
	if ap.Delay != nil {
		for _, d := range ap.Delay.Delays {
			delay = max(delay, d)
		}
	}
	return impulse + delay + ap.ProcRate/50
}

// gaplessFrames is how many more frames the output has than the input (at ProcRate), for the WAV
// header. It goes by the note as it is at the start; a playlist change after that can make it wrong.
func (ap *AudioProcessor) gaplessFrames() int {
	g := &ap.gapless
	if !g.note.ok || ap.Config.Bypass {
		return 0
	}
	frames, held := 0, 0
	if ap.Resampler != nil {
		held = int(math.Round(ap.Resampler.Delay))
	}
	if g.resamplerTaken {
		frames += held
	}
	if g.lead != nil {
		frames += len(g.lead[0])
	}
	if ap.canHold(g.note) {
		return frames - held
	}
	return frames + ap.tailFrames()
}

// playOut sends what the resampler still holds, then the silence that plays out the filters after it.
func (ap *AudioProcessor) playOut(out chan<- [][]float64) {
	if ap.Resampler != nil {
		if rest := ap.Resampler.Flush(); len(rest[0]) > 0 {
			out <- rest
		}
	}
	if ap.Config.Bypass {
		return // no filters to play out
	}
	left := ap.tailFrames()
	ap.Logger.Debug(fmt.Sprintf("%s: gapless: playing the filters out, %d samples", packageName, left))
	for left > 0 {
		// a new block each time, as the stages after this one change it in place
		block := make([][]float64, ap.Decoder.NumChannels)
		for i := range block {
			block[i] = make([]float64, min(left, 4096))
		}
		left -= len(block[0])
		out <- block
	}
}
