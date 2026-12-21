package dng

import (
	"bytes"
	"testing"
)

func readTestFrame(c Compression) *Frame {
	f := noisyFrame(600, 300, 500)
	f.Compression, f.CurveLevels, f.QuantScale = c, 800, 1
	f.Make, f.Model, f.UniqueCameraModel, f.Software = "Maker", "M1", "Maker M1", "test"
	f.BlackLevel, f.WhiteLevel, f.BaselineExposure = 256, 61568, -0.5
	f.ColorMatrix1 = [9]float64{1, -0.25, 0, 0, 1, 0, 0, 0.5, 1}
	f.AsShotNeutral = [3]float64{0.5, 1, 0.625}
	f.CropX, f.CropY, f.CropW, f.CropH = 8, 4, 584, 292
	f.TimeCode, f.FrameRateN, f.FrameRateD = &[8]byte{1, 2, 3, 4}, 30000, 1001
	return f
}

// Read gives what Restore says the compression leaves, and every tag.
func TestReadWhatWriteWrote(t *testing.T) {
	for _, c := range Compressions {
		f := readTestFrame(c)
		var file bytes.Buffer
		if err := Write(&file, f); err != nil {
			t.Fatalf("%v: %v", c, err)
		}
		got, err := Read(file.Bytes())
		if err != nil {
			t.Errorf("%v: %v", c, err)
			continue
		}
		want, err := Restore(f)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got.Data, want.Data) {
			t.Errorf("%v: the image changed", c)
		}
		if *got.TimeCode != *f.TimeCode {
			t.Errorf("%v: timecode %v", c, *got.TimeCode)
		}
		g, w := *got, *f
		g.Data, w.Data, g.TimeCode, w.TimeCode = nil, nil, nil, nil
		w.Compression, w.CurveLevels, w.QuantScale = 0, 0, 0
		if !equalFrames(g, w) {
			t.Errorf("%v: got %+v, want %+v", c, g, w)
		}
	}
}

func equalFrames(a, b Frame) bool {
	sameText := a.Make == b.Make && a.Model == b.Model && a.UniqueCameraModel == b.UniqueCameraModel && a.Software == b.Software
	sameCrop := a.CropX == b.CropX && a.CropY == b.CropY && a.CropW == b.CropW && a.CropH == b.CropH
	return sameText && sameCrop && a.Width == b.Width && a.Height == b.Height && a.BlackLevel == b.BlackLevel &&
		a.WhiteLevel == b.WhiteLevel && a.ColorMatrix1 == b.ColorMatrix1 && a.AsShotNeutral == b.AsShotNeutral &&
		a.BaselineExposure == b.BaselineExposure && a.FrameRateN == b.FrameRateN && a.FrameRateD == b.FrameRateD
}

func TestReadDamaged(t *testing.T) {
	var file bytes.Buffer
	if err := Write(&file, readTestFrame(LosslessJPEG12)); err != nil {
		t.Fatal(err)
	}
	b := file.Bytes()
	for cut := 0; cut < len(b); cut += 1 + len(b)/50 {
		if _, err := Read(b[:cut]); err == nil {
			t.Errorf("no error for %d of %d bytes", cut, len(b))
		}
	}
	const headerBytes = 700
	for i := range headerBytes {
		damaged := bytes.Clone(b)
		damaged[i] ^= 0xff
		_, _ = Read(damaged) // may fail or not, but must not panic
	}
}
