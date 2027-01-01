package LyrionDSPProcessAudio

import "fmt"

// joinGain makes what is left of the last track play at that track's gain. The gain is applied after
// the resampler, the delay and the convolvers, and each of those still holds the last track's input,
// so without this its decay would play at this track's gain. All of them are linear, so scaling what
// they hold by the last gain over this one is exact. The crossfeed comes after the gain and needs nothing.
// Call it once this track's channel gains are known, before any audio is processed.
func (ap *AudioProcessor) joinGain() {
	g := &ap.gapless
	factors := joinFactors(g.gains, ap.ChannelGains)
	if factors == nil {
		return
	}
	ap.Logger.Debug(fmt.Sprintf("%s: gapless: the last track's gain was different, its end is scaled by %.4f", packageName, factors))
	if g.resamplerTaken {
		ap.Resampler.Scale(factors)
	}
	for i, f := range factors {
		if i < len(g.lead) {
			scale(g.lead[i], f)
		}
		if g.dspTaken {
			scale(ap.Delay.Buffers[i], f)
			ap.Convolvers[i].ScaleState(f)
		}
	}
}

func scale(x []float64, f float64) {
	for i := range x {
		x[i] *= f
	}
}

// joinFactors is each channel's last gain over its gain now, or nil if there is nothing to scale.
// A channel that is silent now stays silent, whatever it held.
func joinFactors(last, now []float64) []float64 {
	if len(last) != len(now) {
		return nil
	}
	factors := make([]float64, len(now))
	changed := false
	for i := range now {
		factors[i] = 1
		if now[i] != 0 && now[i] != last[i] {
			factors[i] = last[i] / now[i]
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return factors
}
