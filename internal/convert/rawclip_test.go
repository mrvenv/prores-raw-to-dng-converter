package convert

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"rawconv/internal/cdng"
	"rawconv/internal/dng"
	"rawconv/internal/mov"
)

// writeDNGClip writes a folder of noisy frames.
func writeDNGClip(t *testing.T) string {
	t.Helper()
	const width, height, frames, darkest, noise = 512, 128, 4, 4000, 3000
	dir := filepath.Join(t.TempDir(), "A001.v2") // the dot is part of the name
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	random := rand.New(rand.NewPCG(1, 2))
	for i := range frames {
		var data []byte
		for range width * height {
			data = binary.LittleEndian.AppendUint16(data, uint16(darkest+random.IntN(noise)))
		}
		var b bytes.Buffer
		if err := dng.Write(&b, &dng.Frame{
			Width: width, Height: height, Data: data, Compression: dng.LosslessJPEG, UniqueCameraModel: "Maker M1",
			BlackLevel: testBlack, WhiteLevel: 61568, ColorMatrix1: [9]float64{1, 0, 0, 0, 1, 0, 0, 0, 1},
			AsShotNeutral: [3]float64{0.5, 1, 0.625}, CropW: width, CropH: height, FrameRateN: 24, FrameRateD: 1,
		}); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.dng", i)), b.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestConvertDNGClip(t *testing.T) {
	// Lossless 16-bit noise takes far more than the finest ProRes RAW, so
	// the target is below that.
	const ratio, tolerance = 0.2, 0.02
	input := writeDNGClip(t)
	src := cdng.Source{}
	opt := Options{OutDir: t.TempDir(), Format: FormatProResRAW, Target: parseTarget(t, "20%")}
	res, err := Convert(context.Background(), src, input, opt)
	if err != nil {
		t.Fatal(err)
	}
	source, err := cdng.Open(input)
	if err != nil {
		t.Fatal(err)
	}
	finest, err := source.Packet(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("the finest frame is %.2f of its DNG", float64(len(finest))/float64(source.Sizes()[0]))
	const name = "A001.v2_prores-raw-20pct"
	path := filepath.Join(opt.OutDir, name, name+".mov")
	size, _, err := SourceState(input)
	if err != nil {
		t.Fatal(err)
	}
	if got := fileSize(t, path) / float64(size); got > ratio+tolerance || got < ratio-tolerance {
		t.Errorf("%.3f of the source, want %v", got, ratio)
	}
	clip, err := openMovie(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(clip.movie.Samples) != res.Frames || clip.movie.Tag != mov.TagProResRAWHQ {
		t.Errorf("%d frames tagged %q, want %d", len(clip.movie.Samples), clip.movie.Tag, res.Frames)
	}
	if err := clip.Close(); err != nil {
		t.Error(err)
	}
	if _, err := CheckPassthrough(context.Background(), path, Options{}); err != nil {
		t.Errorf("the result does not decode: %v", err)
	}
	if again, err := Convert(context.Background(), src, input, opt); err != nil || !again.Skipped {
		t.Errorf("converted again: %+v, %v", again, err)
	}

	// Other tuning makes another version of the same size.
	opt.KeepTexture, opt.NoiseAware = true, true
	tuned, err := Convert(context.Background(), src, input, opt)
	if err != nil || tuned.Skipped {
		t.Fatalf("tuned: %+v, %v", tuned, err)
	}
	tunedPath := filepath.Join(opt.OutDir, name+"-psy-noise", name+"-psy-noise.mov")
	if got := fileSize(t, tunedPath) / float64(size); got > ratio+tolerance || got < ratio-tolerance {
		t.Errorf("tuned: %.3f of the source, want %v", got, ratio)
	}
	if again, err := Convert(context.Background(), src, input, opt); err != nil || !again.Skipped {
		t.Errorf("tuned again: %+v, %v", again, err)
	}
	opt.KeepTexture, opt.NoiseAware = false, false

	opt.Format = FormatCinemaDNG
	if _, err := Convert(context.Background(), src, input, opt); !errors.Is(err, errOnlyProResRAW) {
		t.Errorf("CinemaDNG to CinemaDNG: %v", err)
	}
}
