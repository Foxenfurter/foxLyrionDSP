package LyrionDSPProcessAudio

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Foxenfurter/foxAudioLib/foxAudioDecoder"
	"github.com/Foxenfurter/foxAudioLib/foxAudioEncoder"
	"github.com/Foxenfurter/foxAudioLib/foxLog"
	"github.com/Foxenfurter/foxLyrionDSP/LyrionDSPSettings"
)

// player runs tracks through the engine as LMS does, one processor per track, with a filter that
// repeats the sound 30,000 samples later at half level.
type player struct {
	t      *testing.T
	dir    string
	logger *foxLog.Logger
	rate   int // most the player can take, 0 for no limit
	bypass bool
	runs   int
}

func newPlayer(t *testing.T) *player {
	// not t.TempDir, which fails the test on Windows: WriteWavFile leaves its file open
	dir, err := os.MkdirTemp("", "gapless")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	p := &player{t: t, dir: dir}
	logger, err := foxLog.NewLogger(filepath.Join(p.dir, "engine.log"), "test", true)
	if err != nil {
		t.Fatal(err)
	}
	p.logger = logger
	t.Cleanup(logger.Close)
	echo := make([]float64, 32000)
	echo[1000], echo[31000] = 0.5, 0.25
	p.write("echo.wav", 44100, echo)
	return p
}

func (p *player) write(name string, rate int, x []float64) string {
	path := filepath.Join(p.dir, name)
	stereo := [][]float64{x, x}
	foxAudioEncoder.WriteWavFile(path, stereo, rate, 32, 2, true, p.logger)
	return path
}

// play returns what one track sends. An empty note means no note. The track's gain is in dB.
func (p *player) play(url string, rate int, x []float64, gain float64, note string) []float64 {
	p.t.Helper()
	p.runs++
	noteFile := filepath.Join(p.dir, "gapless_test")
	os.Remove(noteFile)
	if note != "" {
		if err := os.WriteFile(noteFile, []byte(note), 0644); err != nil {
			p.t.Fatal(err)
		}
	}
	out := filepath.Join(p.dir, fmt.Sprintf("out%d.wav", p.runs))
	config := &LyrionDSPSettings.ClientConfig{Bypass: p.bypass}
	config.FIRWavFile = filepath.Join(p.dir, "echo.wav")
	config.FIRStrength = 100
	config.Delay.Value = 5
	config.ReplayGain = LyrionDSPSettings.ReplayGainConfig{Enabled: true, Mode: 1}
	ap := &AudioProcessor{
		Config: config, Logger: p.logger,
		AppSettings: &LyrionDSPSettings.AppSettings{TempDataFolder: p.dir},
		Args: &LyrionDSPSettings.Arguments{CleanClientID: "test", TrackURL: url, OutBits: 32, OutputFormat: "WAV",
			InPath: p.write(fmt.Sprintf("in%d.wav", p.runs), rate, x), OutPath: out, MaxSampleRate: p.rate,
			ReplayGain: &LyrionDSPSettings.TrackGains{TrackGain: &gain}},
	}
	if err := ap.Initialize(); err != nil {
		p.t.Fatal(err)
	}
	headerFrames := ap.Encoder.Size / 8
	if p.bypass {
		ap.ByPassProcess()
	} else {
		ap.ProcessAudio()
	}
	if err := ap.SaveDSPResiduals(1, 0); err != nil {
		p.t.Fatal(err)
	}
	ap.Encoder.Close()
	ap.Decoder.Close()
	if ap.Encoder.NumSamples != headerFrames {
		p.t.Errorf("track %s: %d frames sent, header says %d", url, ap.Encoder.NumSamples, headerFrames)
	}
	// the filter is saved in the background, and the next track needs it
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if new(AudioProcessor).loadTestConvolvers(ap) == nil {
			break
		}
		if time.Now().After(end) {
			p.t.Fatal("the filter was not saved")
		}
	}
	got, err := new(foxAudioDecoder.AudioDecoder).LoadFiletoSampleBuffer(out, "WAV", p.logger)
	if err != nil {
		p.t.Fatal(err)
	}
	return got[0]
}

func (ap *AudioProcessor) loadTestConvolvers(from *AudioProcessor) error {
	ap.Logger = from.Logger
	return ap.LoadConvolvers(from.TempFilterPath, "")
}

func tone(n int) []float64 {
	x := make([]float64, n)
	for i := range x {
		x[i] = 0.2*math.Sin(float64(i)*0.02) + 0.1*math.Sin(float64(i)*0.11)
	}
	return x
}

func peak(x []float64) (top float64) {
	for _, v := range x {
		top = math.Max(top, math.Abs(v))
	}
	return top
}

func compare(t *testing.T, what string, got, want []float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s: %d samples, want %d", what, len(got), len(want))
		return
	}
	worst, at := 0.0, 0
	for i := range got {
		if d := math.Abs(got[i] - want[i]); d > worst {
			worst, at = d, i
		}
	}
	if worst > 1e-6 {
		t.Errorf("%s: off by %.3g at sample %d of %d", what, worst, at, len(got))
	}
}

func note(continues, follows int, prev, this, next string) string {
	return fmt.Sprintf("continues=%d\nprev=%s\nthis=%s\nfollows=%d\nnext=%s\n", continues, prev, this, follows, next)
}

const cd = "44100:2"

func TestLastTrackPlaysItsFilterOut(t *testing.T) {
	x := tone(50001)
	got := newPlayer(t).play("a", 44100, x, 0, note(0, 0, "", cd, ""))
	if len(got) < len(x)+30000 {
		t.Fatalf("%d samples for %d in: the repeat is cut off", len(got), len(x))
	}
	if end := peak(got[len(x)+5000 : len(x)+28000]); end < 0.01 {
		t.Errorf("no repeat after the end of the input: peak %g", end)
	}
	if end := peak(got[len(got)-400:]); end > 1e-4 {
		t.Errorf("still playing at the end: peak %g", end)
	}
	// without a note it ends with the input, as it did before there were notes
	if got := newPlayer(t).play("a", 44100, x, 0, ""); len(got) != len(x) {
		t.Errorf("no note: %d samples, want %d", len(got), len(x))
	}
}

// Three tracks played gaplessly must be the same as one long track, resampled or not.
func TestGaplessTracksAreOneStream(t *testing.T) {
	for _, c := range []struct{ source, playerMax int }{{44100, 0}, {96000, 48000}} {
		x := tone(150000)
		f := fmt.Sprintf("%d:2", c.source)
		whole := newPlayer(t)
		whole.rate = c.playerMax
		// play something first, so that both load the filter from its file
		whole.play("x", c.source, x[:9000], 0, note(0, 0, "", f, ""))
		want := whole.play("w", c.source, x, 0, note(0, 0, "", f, ""))

		p := newPlayer(t)
		p.rate = c.playerMax
		p.play("x", c.source, x[:9000], 0, note(0, 0, "", f, ""))
		got := p.play("a", c.source, x[:60002], 0, note(0, 1, "", f, f))
		got = append(got, p.play("b", c.source, x[60002:70000], 0, note(1, 1, "a", f, f))...)
		got = append(got, p.play("c", c.source, x[70000:], 0, note(1, 0, "b", f, ""))...)
		compare(t, fmt.Sprintf("%d Hz, player limit %d", c.source, c.playerMax), got, want)
	}
}

// The saved state is only for the track that continues the one that saved it.
func TestOtherTracksStartAfresh(t *testing.T) {
	x := tone(40000)
	silence := make([]float64, 40000)
	for _, c := range []struct {
		name, note string
		carried    bool
	}{
		{"continues", note(1, 0, "a", cd, ""), true},
		{"seek or skip", note(0, 0, "", cd, ""), false},
		{"continues another track", note(1, 0, "z", cd, ""), false},
	} {
		p := newPlayer(t)
		p.play("a", 44100, x, 0, note(0, 1, "", cd, cd))
		carried := peak(p.play("b", 44100, silence, 0, c.note)) > 0.01
		if carried != c.carried {
			t.Errorf("%s: last track heard is %v, want %v", c.name, carried, c.carried)
		}
		if _, err := os.Stat(filepath.Join(p.dir, "dsp_residuals_test.gob")); !os.IsNotExist(err) {
			t.Errorf("%s: a state is left behind", c.name)
		}
	}
}

func TestBypassHoldsNothing(t *testing.T) {
	p := newPlayer(t)
	p.bypass, p.rate = true, 48000
	x := tone(40000)
	if got := p.play("a", 96000, x, 0, note(0, 1, "", "96000:2", "96000:2")); len(got) != 20000 {
		t.Errorf("%d samples, want 20000", len(got))
	}
}

func TestCanHold(t *testing.T) {
	for _, c := range []struct {
		follows    int
		this, next string
		limit      int
		mode       string
		want       bool
	}{
		{1, cd, cd, 0, "", true},
		{0, cd, "", 0, "", false},
		{1, cd, "0:0", 0, "", true}, // not known
		{1, cd, "", 0, "", true},
		{1, cd, "96000:2", 0, "", false},
		{1, cd, "44100:1", 0, "", false},
		{1, "96000:2", "192000:2", 48000, "", true}, // both go to 48 kHz
		{1, cd, "192000:2", 96000, "fixed", true},
		{1, cd, "96000:2", 192000, "highest", false},
		{1, "96000:2", "192000:1", 48000, "", false},
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "note")
		os.WriteFile(path, []byte(note(0, c.follows, "", c.this, c.next)), 0644)
		n := readGaplessNote(path)
		ap := &AudioProcessor{Config: &LyrionDSPSettings.ClientConfig{}, Args: &LyrionDSPSettings.Arguments{MaxSampleRate: c.limit, RateMode: c.mode, OutputFormat: "FLC"}}
		ap.ProcRate = outputRate(n.this.rate, c.limit, "FLC", c.mode)
		if got := ap.canHold(n); got != c.want {
			t.Errorf("follows %d, %s then %s, limit %d: %v, want %v", c.follows, c.this, c.next, c.limit, got, c.want)
		}
	}
}

func TestReadGaplessNote(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note")
	if readGaplessNote(path).ok {
		t.Error("a missing note was read")
	}
	url := "http://host/Track.flac?id=A&x=b=c"
	os.WriteFile(path, []byte(note(1, 1, url, cd, "96000:1")), 0644)
	want := gaplessNote{ok: true, continues: true, follows: true, prev: url, this: trackFormat{44100, 2}, next: trackFormat{96000, 1}}
	if got := readGaplessNote(path); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// Each track must be heard at its own gain, its decay included, whatever gain the next one has.
func TestEachTrackKeepsItsGain(t *testing.T) {
	for _, c := range []struct {
		first, second, playerMax int
		note                     bool
	}{
		{44100, 44100, 0, true},
		{44100, 44100, 0, false},
		{96000, 96000, 48000, true},
		{96000, 192000, 48000, true}, // the source rate changes, the output rate does not
		{96000, 48000, 48000, true},
		{48000, 96000, 48000, true},
	} {
		what := fmt.Sprintf("%d then %d Hz, note %v", c.first, c.second, c.note)
		f1, f2 := fmt.Sprintf("%d:2", c.first), fmt.Sprintf("%d:2", c.second)
		a, b := tone(60003*c.first/48000), tone(50000*c.second/48000)
		const gainA, gainB = -3.0, -15.0
		newPlayer := func() *player {
			p := newPlayer(t)
			p.rate = c.playerMax
			p.play("x", c.first, a[:9000], 0, note(0, 0, "", f1, ""))
			return p
		}
		// each alone, played out to its end, to be added together
		start := len(a) * 48000 / c.first
		if c.playerMax == 0 {
			start = len(a)
		}
		aloneA, aloneB := a, b
		if c.first == c.second {
			// one stream: silence in place of the other track, as the resampler works across the join
			aloneA = append(slices.Clone(a), make([]float64, len(b))...)
			aloneB = append(make([]float64, len(a)), b...)
			start = 0
		}
		wantA := newPlayer().play("a", c.first, aloneA, gainA, note(0, 0, "", f1, ""))
		wantB := newPlayer().play("b", c.second, aloneB, gainB, note(0, 0, "", f2, ""))

		noteA, noteB := note(0, 1, "", f1, f2), note(1, 0, "a", f2, "")
		if !c.note {
			noteA, noteB = "", ""
		}
		p := newPlayer()
		got := p.play("a", c.first, a, gainA, noteA)
		got = append(got, p.play("b", c.second, b, gainB, noteB)...)

		want := make([]float64, max(len(wantA), start+len(wantB)))
		copy(want, wantA)
		for i, v := range wantB {
			want[start+i] += v
		}
		if !c.note {
			want = want[:len(got)]
		}
		compare(t, what, got, want)
	}
}

func TestJoinFactors(t *testing.T) {
	for _, c := range []struct{ last, now, want []float64 }{
		{[]float64{0.5, 0.5}, []float64{0.25, 0.5}, []float64{2, 1}},
		{[]float64{0.5, 0.5}, []float64{0.5, 0.5}, nil},
		{[]float64{0.5, 0.5}, []float64{0, 0.25}, []float64{1, 2}},
		{[]float64{0, 0.5}, []float64{0.5, 0.5}, []float64{0, 1}},
		{nil, []float64{0.5, 0.5}, nil}, // the last track's gains are not known
		{[]float64{0.5}, []float64{0.5, 0.5}, nil},
	} {
		if got := joinFactors(c.last, c.now); !slices.Equal(got, c.want) {
			t.Errorf("from %v to %v: got %v, want %v", c.last, c.now, got, c.want)
		}
	}
}
