package convert

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rawconv/internal/dng"
	"rawconv/internal/media"
	"rawconv/internal/mov"
	"rawconv/internal/prr"
	"rawconv/internal/testclip"
	"rawconv/internal/transrate"
)

const testClipFrames = 9

// writeTestClip writes a clip of noise and returns its path, with a source
// that describes it.
func writeTestClip(t *testing.T, frame testclip.Frame, l testclip.Layout) (string, *fakeSource) {
	t.Helper()
	var packets [][]byte
	for i := range testClipFrames {
		frame.Seed = uint64(i)
		packets = append(packets, testclip.Packet(frame))
	}
	path := filepath.Join(t.TempDir(), "clip.mov")
	if err := os.WriteFile(path, testclip.Movie(packets, l), 0o600); err != nil {
		t.Fatal(err)
	}
	src := newFakeSource(media.ProResRAWCodec)
	src.probe.Width, src.probe.Height, src.probe.Frames = frame.Width, frame.Height, testClipFrames
	return path, src
}

func parseTarget(t *testing.T, s string) transrate.Target {
	t.Helper()
	target, err := transrate.ParseTarget(s)
	if err != nil {
		t.Fatal(err)
	}
	return target
}

func fileSize(t *testing.T, path string) float64 {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return float64(st.Size())
}

func TestRecompress(t *testing.T) {
	const tolerance = 0.03
	hq := testclip.Layout{Tag: mov.TagProResRAWHQ}
	standard := testclip.Layout{Tag: mov.TagProResRAW, MovieFirst: true, LongOffsets: true}
	for name, c := range map[string]struct {
		frame    testclip.Frame
		layout   testclip.Layout
		wantName string
		target   string
		ratio    float64 // 0: not checked
		tag      string
	}{
		"half of HQ":           {testclip.HQ, hq, "clip_prores-raw-50pct", "50%", 0.5, mov.TagProResRAWHQ},
		"70% of standard":      {testclip.Standard, standard, "clip_prores-raw-70pct", "70%", 0.7, mov.TagProResRAW},
		"HQ to standard":       {testclip.HQ, hq, "clip_prores-raw-standard", "standard", 0, mov.TagProResRAW},
		"already small enough": {testclip.HQ, hq, "clip_prores-raw-1GB", "1G", 1, mov.TagProResRAWHQ},
	} {
		t.Run(name, func(t *testing.T) {
			input, src := writeTestClip(t, c.frame, c.layout)
			opt := Options{OutDir: t.TempDir(), Format: FormatProResRAW, Target: parseTarget(t, c.target)}
			res, err := Convert(context.Background(), src, input, opt)
			if err != nil {
				t.Fatal(err)
			}
			if res.Frames != testClipFrames || res.OutDir != filepath.Join(opt.OutDir, c.wantName) || res.Header.Width != c.frame.Width {
				t.Errorf("result %+v", res)
			}
			path := filepath.Join(res.OutDir, c.wantName+".mov")
			if got := fileSize(t, path) / fileSize(t, input); c.ratio > 0 && math.Abs(got-c.ratio) > tolerance*c.ratio {
				t.Errorf("%.3f of the source, want %v", got, c.ratio)
			}
			clip, err := openMovie(path)
			if err != nil {
				t.Fatal(err)
			}
			if clip.movie.Tag != c.tag {
				t.Errorf("tag %q, want %q", clip.movie.Tag, c.tag)
			}
			if err := clip.Close(); err != nil {
				t.Error(err)
			}
			if _, err := CheckPassthrough(context.Background(), path, Options{}); err != nil {
				t.Errorf("the result does not decode: %v", err)
			}
			if again, err := Convert(context.Background(), src, input, opt); err != nil || !again.Skipped {
				t.Errorf("second run: %+v, %v", again, err)
			}
			if err := os.Truncate(path, 100); err != nil {
				t.Fatal(err)
			}
			if again, err := Convert(context.Background(), src, input, opt); err != nil || again.Skipped {
				t.Errorf("a damaged clip was kept: %v", err)
			}
		})
	}
}

func TestRecompressWarnsWhenTooSmall(t *testing.T) {
	input, src := writeTestClip(t, testclip.HQ, testclip.Layout{Tag: mov.TagProResRAWHQ})
	var log []string
	opt := Options{OutDir: t.TempDir(), Format: FormatProResRAW, Target: parseTarget(t, "1%"),
		Log: func(s string) { log = append(log, s) }}
	if _, err := Convert(context.Background(), src, input, opt); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(log, "\n"), "coarsest quantisation") {
		t.Errorf("no warning in %q", log)
	}
}

func TestCancelledRecompressLeavesNoClip(t *testing.T) {
	input, src := writeTestClip(t, testclip.HQ, testclip.Layout{Tag: mov.TagProResRAWHQ})
	ctx, cancel := context.WithCancel(context.Background())
	opt := Options{OutDir: t.TempDir(), Format: FormatProResRAW, Target: parseTarget(t, "50%"),
		Progress: func(done, _ int) {
			if done == 2 {
				cancel()
			}
		}}
	res, err := Convert(ctx, src, input, opt)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	files, err := os.ReadDir(res.OutDir)
	if err != nil || len(files) != 1 || files[0].Name() != metadataFileName {
		t.Errorf("left behind: %v, %v", files, err)
	}
	opt.Progress = nil
	if again, err := Convert(context.Background(), src, input, opt); err != nil || again.Skipped || again.Frames != testClipFrames {
		t.Errorf("the next run: %+v, %v", again, err)
	}
}

func TestValidateProResRAW(t *testing.T) {
	half := parseTarget(t, "50%")
	for name, c := range map[string]struct {
		opt  Options
		want error
	}{
		"ok":        {Options{Format: FormatProResRAW, Target: half}, nil},
		"no target": {Options{Format: FormatProResRAW}, errNoTarget},
		"tuning":    {Options{Format: FormatProResRAW, Target: half, Texture: 100, Noise: 100}, nil},
		"DNG tuned": {Options{Texture: 100, Compression: dng.LosslessJPEG12}, errNoTexture},
		"DNG noise": {Options{Noise: 100, Compression: dng.LosslessJPEG}, errNoCurve},
		"frames":    {Options{Format: FormatProResRAW, Target: half, Range: media.Range{Count: 5}}, nil},
	} {
		if err := c.opt.Validate(); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRestoreProResRAW(t *testing.T) {
	input, _ := writeTestClip(t, testclip.Standard, testclip.Layout{Tag: mov.TagProResRAW})
	shown := job{pkt: testclip.Packet(testclip.Standard)}
	var err error
	if shown.hdr, err = prr.ParseHeader(shown.pkt); err != nil {
		t.Fatal(err)
	}
	p := &Preview{input: input, first: shown, shown: shown}
	got, err := p.RestoreProResRAW(context.Background(), Options{Target: parseTarget(t, "50%"), Texture: 100})
	if err != nil {
		t.Fatal(err)
	}
	if want := len(p.first.pkt) / 2; got.Size > want || got.Size < want*9/10 || got.Limited {
		t.Errorf("%d bytes (limited %v), want about %d", got.Size, got.Limited, want)
	}
	if want := testclip.Standard.Width * testclip.Standard.Height * bytesPerSensel; len(got.Data) != want {
		t.Errorf("%d bytes of sensels, want %d", len(got.Data), want)
	}
}
