package dng

import (
	"bytes"
	"math"
	"testing"
)

// Restore must give what a reader of the written file gets.
func TestRestoreMatchesWrittenFile(t *testing.T) {
	const w, h = 600, 400
	f := noisyFrame(w, h, 64)
	f.BlackLevel, f.Compression, f.QuantScale = 256, ResolveRatio8, 0.5
	r, err := Restore(f)
	if err != nil {
		t.Fatal(err)
	}
	var file bytes.Buffer
	if err := Write(&file, f); err != nil {
		t.Fatal(err)
	}
	for i, want := range decodeDCTFrame(t, file.Bytes(), w, h) {
		if got := float64(le.Uint16(r.Data[bytesPerSample*i:])); got != want {
			t.Fatalf("sample %d: got %v, the file has %v", i, got, want)
		}
	}
	if r.Size <= 0 || r.Size >= file.Len() {
		t.Errorf("size %d, whole file %d", r.Size, file.Len())
	}
}

func TestRestoreLossless(t *testing.T) {
	f := noisyFrame(64, 32, 64)
	for _, c := range []Compression{Uncompressed, LosslessJPEG} {
		f.Compression = c
		r, err := Restore(f)
		if err != nil || !bytes.Equal(r.Data, f.Data) {
			t.Errorf("%v: changed the data, err %v", c, err)
		}
	}
}

func TestRestoreCurve(t *testing.T) {
	f := noisyFrame(64, 32, 64)
	f.Compression = LosslessJPEG12
	r, err := Restore(f)
	if err != nil {
		t.Fatal(err)
	}
	const maxStep = 2.0 * maxSample16 / levels12 // the 12-bit curve's widest step
	for i := 0; i < len(f.Data); i += bytesPerSample {
		if d := math.Abs(float64(le.Uint16(f.Data[i:])) - float64(le.Uint16(r.Data[i:]))); d > maxStep {
			t.Fatalf("sample %d is off by %v, more than a step", i/bytesPerSample, d)
		}
	}
}
