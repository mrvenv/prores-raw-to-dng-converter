package dng

import (
	"fmt"
	"runtime"
	"sync"

	"rawconv/internal/dctjpeg"
)

// Restored is a frame as a reader gets it back from the file.
type Restored struct {
	// Data is laid out like Frame.Data and linear again.
	Data []byte
	// Size is how many bytes the compressed image takes.
	Size int
}

// Restore compresses f as Write does and undoes it, to show what the
// compression changes. f.Data is returned as is when nothing is lost.
func Restore(f *Frame) (Restored, error) {
	img, err := encodeImage(f)
	if err != nil {
		return Restored{}, err
	}
	r := Restored{Data: f.Data, Size: img.size()}
	switch f.Compression {
	case Uncompressed, LosslessJPEG:
		return r, nil
	}
	if f.Compression.IsDCT() {
		r.Data, err = restoreDCT(f, img.chunks)
		return r, err
	}
	levels, err := f.curveLevels()
	if err != nil {
		return Restored{}, err
	}
	// Lossless JPEG returns the curve's codes unchanged, so only the curve
	// itself has to be applied and undone.
	c := curveFor(levels, f.BlackLevel)
	r.Data = make([]byte, len(f.Data))
	for i := 0; i+1 < len(f.Data); i += bytesPerSample {
		le.PutUint16(r.Data[i:], uint16(c.table[c.encode[le.Uint16(f.Data[i:])]]))
	}
	return r, nil
}

// ImageSize is how many bytes the image of f takes once compressed.
func ImageSize(f *Frame) (int64, error) {
	img, err := encodeImage(f)
	if err != nil {
		return 0, err
	}
	return int64(img.size()), nil
}

func (e encodedImage) size() int {
	size := 0
	for _, c := range e.chunks {
		size += len(c)
	}
	return size
}

// restoreDCT decodes the tiles of f written by encodeDCT.
func restoreDCT(f *Frame, tiles [][]byte) ([]byte, error) {
	t, table := dctTiling(f), curveFor(levels12, f.BlackLevel).table
	out := make([]byte, len(f.Data))
	errs := make([]error, len(tiles))
	var wg sync.WaitGroup
	slots := make(chan struct{}, runtime.NumCPU())
	for i, data := range tiles {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			img, err := dctjpeg.Decode(data)
			if err != nil {
				errs[i] = fmt.Errorf("dng: decoding tile %d: %w", i, err)
				return
			}
			// Tiles do not overlap, so they write to out without a lock.
			x0, y0 := t.origin(f, i)
			for y := 0; y < t.height && y0+y < f.Height; y++ {
				for x := 0; x < t.width && x0+x < f.Width; x++ {
					v := table[min(int(img.Samples[y*t.width+x]), len(table)-1)]
					le.PutUint16(out[((y0+y)*f.Width+x0+x)*bytesPerSample:], uint16(v))
				}
			}
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
