package LyrionDSPProcessAudio

import (
	"fmt"
	"math"
	"strings"

	"github.com/Foxenfurter/foxAudioLib/foxAudioEncoder/foxAdapterEncoder"
	"github.com/Foxenfurter/foxAudioLib/foxStreamResampler"
)

// The highest rates for each output format
const (
	maxFlacRate = 384000
	maxWavRate  = 768000
)

// The values of --ratemode. Any other is rateMatch
const (
	rateMatch   = "match"   // the source's rate where possible
	rateHighest = "highest" // the highest multiple of the source's 44.1 or 48 kHz that the player takes
	rateFixed   = "fixed"   // --maxsamplerate for every track
)

// outputRate returns the rate to process and send a source at. The plugin's Output.pm works it out the same way.
func outputRate(sourceRate, maxRate int, format, mode string) int {
	// without a rate from the plugin there is nothing to go up to
	if maxRate > 0 {
		switch mode {
		case rateHighest:
			if !strings.EqualFold(format, "MP3") {
				return familyRate(sourceRate, rateLimit(maxRate, format))
			}
		case rateFixed:
			return matchRate(maxRate, 0, format)
		}
	}
	return matchRate(sourceRate, maxRate, format)
}

// matchRate returns the source's own rate, unless the player (playerMax, 0 if not limited) or the output format
// does not allow it. Then it is the highest one allowed in the source's family.
func matchRate(sourceRate, playerMax int, format string) int {
	if strings.EqualFold(format, "MP3") {
		return foxAdapterEncoder.MP3SampleRate(sourceRate, playerMax)
	}
	limit := rateLimit(playerMax, format)
	if sourceRate <= limit {
		return sourceRate
	}
	return familyRate(sourceRate, limit)
}

// rateLimit is the highest rate that the player and the output format both take
func rateLimit(playerMax int, format string) int {
	limit := maxWavRate
	if strings.EqualFold(format, "FLC") {
		limit = maxFlacRate
	}
	if playerMax > 0 {
		limit = min(limit, playerMax)
	}
	return limit
}

// familyRate is the highest rate up to limit that is 44.1 or 48 kHz doubled, whichever the source is a multiple
// of, so that the conversion is a whole-number ratio
func familyRate(sourceRate, limit int) int {
	rate := 48000
	if sourceRate%11025 == 0 {
		rate = 44100
	}
	if rate > limit {
		return limit
	}
	for rate*2 <= limit {
		rate *= 2
	}
	return rate
}

// setupResampler sets ProcRate and, if the source is at another rate, the resampler that takes it
// there ahead of the DSP. The filter is flat to 40 kHz, or to 91% of the band at 48 kHz and below.
func (ap *AudioProcessor) setupResampler() error {
	ap.ProcRate = outputRate(ap.Decoder.SampleRate, ap.Args.MaxSampleRate, ap.Args.OutputFormat, ap.Args.RateMode)
	if ap.ProcRate == ap.Decoder.SampleRate {
		return nil
	}
	filter := foxStreamResampler.Choice{Length: foxStreamResampler.Wide, Phase: foxStreamResampler.Linear}
	r, err := foxStreamResampler.New(ap.Decoder.SampleRate, ap.ProcRate, ap.Decoder.NumChannels, filter, filter)
	if err != nil {
		return err
	}
	ap.Resampler = r
	ap.Logger.Debug(fmt.Sprintf("%s:setupResampler: %d => %d Hz, filter %s, vector loops %t",
		packageName, r.InRate, r.OutRate, r.Choice, foxStreamResampler.SIMD()))
	return nil
}

// resampledSize converts an output size in bytes from the source's rate to ProcRate, in whole frames.
func (ap *AudioProcessor) resampledSize(size int64, frameBytes int) int64 {
	if ap.Resampler == nil || frameBytes == 0 {
		return size
	}
	frames := float64(size/int64(frameBytes)) * float64(ap.ProcRate) / float64(ap.Decoder.SampleRate)
	return int64(math.Round(frames)) * int64(frameBytes)
}

// resampleStage resamples the decoder's output, or passes it straight through. The last output needs input that is
// yet to come (0.8 ms of it at 96 kHz, 2.7 ms at 48 kHz), so it is held in the state saved for the next track, which
// starts with it. That makes a gapless join seamless. If nothing follows, playOut sends it and plays the filters out.
func (ap *AudioProcessor) resampleStage(in chan [][]float64, buffer int) chan [][]float64 {
	lead := ap.gapless.lead
	if ap.Resampler == nil && !ap.gapless.note.ok && lead == nil {
		return in
	}
	out := make(chan [][]float64, buffer)
	go func() {
		defer close(out)
		if len(lead) > 0 && len(lead[0]) > 0 {
			out <- lead
		}
		for block := range in {
			if ap.Resampler != nil {
				block = ap.Resampler.Process(block)
			}
			if len(block) > 0 && len(block[0]) > 0 {
				out <- block
			}
		}
		if !ap.endHold() {
			ap.playOut(out)
		}
	}()
	return out
}
