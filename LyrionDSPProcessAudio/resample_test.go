package LyrionDSPProcessAudio

import (
	"math"
	"testing"

	"github.com/Foxenfurter/foxAudioLib/foxAudioDecoder"
	"github.com/Foxenfurter/foxAudioLib/foxStreamResampler"
)

func TestOutputRate(t *testing.T) {
	for _, c := range []struct {
		source, playerMax int
		format            string
		want              int
	}{
		{192000, 0, "FLC", 192000}, {192000, 96000, "FLC", 96000}, {176400, 96000, "flc", 88200}, {44100, 96000, "FLC", 44100},
		{768000, 0, "FLC", 384000}, {705600, 0, "FLC", 352800}, {705600, 768000, "FLC", 352800},
		{768000, 0, "PCM", 768000}, {705600, 0, "WAV", 705600}, {1536000, 0, "WAV", 768000}, {1411200, 0, "WAV", 705600},
		{96000, 88200, "WAV", 48000}, {88200, 48000, "WAV", 44100}, {96000, 44100, "FLC", 44100}, {64000, 48000, "FLC", 48000}, {96000, 48000, "WAV", 48000}, {96000, 48000, "", 48000},
		{192000, 96000, "MP3", 48000}, {88200, 0, "MP3", 44100}, {44100, 0, "MP3", 44100}, {96000, 44100, "MP3", 44100},
	} {
		if got := outputRate(c.source, c.playerMax, c.format, ""); got != c.want {
			t.Errorf("%d Hz to %q, player max %d: got %d, want %d", c.source, c.format, c.playerMax, got, c.want)
		}
	}
}

func TestOutputRateModes(t *testing.T) {
	for _, c := range []struct {
		source, max  int
		format, mode string
		want         int
	}{
		{44100, 192000, "FLC", "highest", 176400}, {96000, 192000, "FLC", "highest", 192000}, {44100, 768000, "FLC", "highest", 352800},
		{48000, 768000, "WAV", "highest", 768000}, {705600, 192000, "WAV", "highest", 176400}, {22050, 96000, "FLC", "highest", 88200},
		{32000, 96000, "FLC", "highest", 96000}, {48000, 44100, "FLC", "highest", 44100}, {44100, 0, "FLC", "highest", 44100},
		{96000, 48000, "MP3", "highest", 48000}, {88200, 48000, "MP3", "highest", 44100},
		{44100, 96000, "FLC", "fixed", 96000}, {192000, 96000, "FLC", "fixed", 96000}, {96000, 44100, "WAV", "fixed", 44100},
		{96000, 96000, "FLC", "fixed", 96000}, {48000, 705600, "FLC", "fixed", 352800}, {44100, 0, "FLC", "fixed", 44100},
		{44100, 48000, "MP3", "fixed", 48000}, {48000, 44100, "MP3", "fixed", 44100}, {44100, 96000, "FLC", "match", 44100},
	} {
		if got := outputRate(c.source, c.max, c.format, c.mode); got != c.want {
			t.Errorf("%d Hz to %q, %s %d: got %d, want %d", c.source, c.format, c.mode, c.max, got, c.want)
		}
	}
}

// Two tracks, the second starting from the first one's saved state, must give the same samples as one long track.
func TestResampleStageIsGapless(t *testing.T) {
	filter := foxStreamResampler.Choice{Length: foxStreamResampler.Wide}
	run := func(state []byte, from, to int) ([]float64, []byte) {
		r, err := foxStreamResampler.New(192000, 96000, 1, filter, filter)
		if err != nil {
			t.Fatal(err)
		}
		if state != nil {
			if err := r.SetState(state); err != nil {
				t.Fatal(err)
			}
		}
		ap := &AudioProcessor{Resampler: r}
		in := make(chan [][]float64)
		go func() {
			defer close(in)
			for ; from < to; from += 1000 {
				block := make([]float64, min(1000, to-from))
				for i := range block {
					block[i] = math.Sin(float64(from+i) * 0.05)
				}
				in <- [][]float64{block}
			}
		}()
		var got []float64
		for block := range ap.resampleStage(in, 1) {
			got = append(got, block[0]...)
		}
		state, err = r.State()
		if err != nil {
			t.Fatal(err)
		}
		return got, state
	}
	whole, _ := run(nil, 0, 50000)
	first, state := run(nil, 0, 20001)
	second, _ := run(state, 20001, 50000)
	joined := append(first, second...)
	if len(joined) != len(whole) {
		t.Fatalf("%d samples joined, %d whole", len(joined), len(whole))
	}
	for i := range whole {
		if joined[i] != whole[i] {
			t.Fatalf("sample %d is %v, want %v", i, joined[i], whole[i])
		}
	}
}

func TestResampleStagePassesThrough(t *testing.T) {
	ap := &AudioProcessor{Decoder: &foxAudioDecoder.AudioDecoder{SampleRate: 96000}, ProcRate: 96000}
	in := make(chan [][]float64)
	if ap.resampleStage(in, 1) != in {
		t.Error("a source already at the output rate must not go through a stage")
	}
	if got := ap.resampledSize(1234, 6); got != 1234 {
		t.Errorf("size changed to %d", got)
	}
}
