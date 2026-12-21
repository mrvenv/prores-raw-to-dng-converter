package dng

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"sync"

	"rawconv/internal/dctjpeg"
	"rawconv/internal/jpegbits"
	"rawconv/internal/ljpeg"
)

var errTruncated = errors.New("dng: file is cut short")

// maxReadPixels rejects a damaged size before memory is allocated.
const maxReadPixels = 1 << 28

// Read decodes a DNG in one of the layouts Write produces: little-endian,
// RGGB, the image in the first IFD, stored as an uncompressed 16-bit strip or
// as JPEG tiles. Data comes back linear, whatever Compression says; the fields
// that only steer the compression are left empty, and so are the shooting
// parameters and dates.
func Read(b []byte) (*Frame, error) {
	r, err := readIFD(b)
	if err != nil {
		return nil, err
	}
	f, err := r.frame()
	if err != nil {
		return nil, err
	}
	switch compression := r.long(tagCompression); compression {
	case compressionNone:
		return f, r.readStrip(f)
	case compressionJPEG:
		return f, r.readTiles(f)
	default:
		return nil, fmt.Errorf("dng: compression %d is not supported", compression)
	}
}

// ifdReader holds the values of an IFD by tag.
type ifdReader struct {
	file    []byte
	entries map[uint16]entry
}

func readIFD(b []byte) (*ifdReader, error) {
	if len(b) < tiffHeaderSize {
		return nil, errTruncated
	}
	if string(b[:2]) != tiffLittleEndianMark || le.Uint16(b[2:]) != tiffMagic {
		return nil, errors.New("dng: not a little-endian TIFF file")
	}
	pos := int64(le.Uint32(b[4:]))
	if pos+2 > int64(len(b)) {
		return nil, errTruncated
	}
	r := &ifdReader{file: b, entries: map[uint16]entry{}}
	count := int64(le.Uint16(b[pos:]))
	pos += 2
	if pos+count*ifdEntrySize > int64(len(b)) {
		return nil, errTruncated
	}
	for ; count > 0; count, pos = count-1, pos+ifdEntrySize {
		e := entry{tag: le.Uint16(b[pos:]), typ: le.Uint16(b[pos+2:]), count: le.Uint32(b[pos+4:])}
		size, from := int64(e.count)*int64(sizeOf(e.typ)), pos+8
		if size > inlineValueSize {
			from = int64(le.Uint32(b[pos+8:]))
		}
		if from+size > int64(len(b)) {
			return nil, errTruncated
		}
		e.data = b[from : from+size]
		r.entries[e.tag] = e
	}
	return r, nil
}

// numbers are the values of a tag; none if it is missing or not numeric.
func (r *ifdReader) numbers(tag uint16) []float64 {
	e := r.entries[tag]
	var out []float64
	for i := range int(e.count) {
		v := e.data[i*sizeOf(e.typ):]
		switch e.typ {
		case typeByte:
			out = append(out, float64(v[0]))
		case typeShort:
			out = append(out, float64(le.Uint16(v)))
		case typeLong:
			out = append(out, float64(le.Uint32(v)))
		case typeRational:
			out = append(out, float64(le.Uint32(v))/float64(le.Uint32(v[4:])))
		case typeSRational:
			out = append(out, float64(int32(le.Uint32(v)))/float64(int32(le.Uint32(v[4:]))))
		default:
			return nil
		}
	}
	return out
}

// long is the first value of a tag as a whole number, 0 if there is none.
func (r *ifdReader) long(tag uint16) int {
	if v := r.numbers(tag); len(v) > 0 && v[0] >= 0 && v[0] <= math.MaxUint32 {
		return int(v[0])
	}
	return 0
}

func (r *ifdReader) text(tag uint16) string {
	return strings.TrimRight(string(r.entries[tag].data), "\x00")
}

// frame reads everything but the image.
func (r *ifdReader) frame() (*Frame, error) {
	f := &Frame{
		Width: r.long(tagImageWidth), Height: r.long(tagImageLength),
		Make: r.text(tagMake), Model: r.text(tagModel), UniqueCameraModel: r.text(tagUniqueCameraModel),
		Software: r.text(tagSoftware), Description: r.text(tagImageDescription),
		BlackLevel: r.long(tagBlackLevel), WhiteLevel: r.long(tagWhiteLevel),
	}
	if f.Width <= 0 || f.Height <= 0 || f.Width > maxReadPixels/f.Height {
		return nil, fmt.Errorf("dng: bad image size %dx%d", f.Width, f.Height)
	}
	if !bytes.Equal(r.entries[tagCFAPattern].data, cfaPatternRGGB) {
		return nil, errors.New("dng: not an RGGB sensor image")
	}
	if len(r.numbers(tagBlackLevel)) > 1 || f.WhiteLevel <= f.BlackLevel {
		return nil, errors.New("dng: unsupported black or white level")
	}
	for _, field := range []struct {
		tag uint16
		out []float64
	}{{tagColorMatrix1, f.ColorMatrix1[:]}, {tagAsShotNeutral, f.AsShotNeutral[:]}} {
		if copy(field.out, r.numbers(field.tag)) != len(field.out) {
			return nil, fmt.Errorf("dng: tag %d is missing or too short", field.tag)
		}
	}
	if v := r.numbers(tagBaselineExposure); len(v) > 0 {
		f.BaselineExposure = v[0]
	}
	if origin, size := r.numbers(tagDefaultCropOrigin), r.numbers(tagDefaultCropSize); len(origin) == 2 && len(size) == 2 {
		f.CropX, f.CropY, f.CropW, f.CropH = int(origin[0]), int(origin[1]), int(size[0]), int(size[1])
	}
	if code := r.entries[tagTimeCodes].data; len(code) >= 8 {
		f.TimeCode = (*[8]byte)(slices.Clone(code[:8]))
	}
	if rate := r.entries[tagFrameRate]; rate.count == 1 && len(rate.data) == 8 {
		f.FrameRateN, f.FrameRateD = int(le.Uint32(rate.data)), int(le.Uint32(rate.data[4:]))
	}
	f.Data = make([]byte, f.Width*f.Height*bytesPerSample)
	return f, nil
}

// chunks are the strips or tiles of the image.
func (r *ifdReader) chunks(offsetsTag, countsTag uint16, want int) ([][]byte, error) {
	offsets, counts := r.numbers(offsetsTag), r.numbers(countsTag)
	if len(offsets) != want || len(counts) != want {
		return nil, fmt.Errorf("dng: %d image parts, want %d", len(offsets), want)
	}
	out := make([][]byte, want)
	for i := range out {
		from, to := int64(offsets[i]), int64(offsets[i])+int64(counts[i])
		if to > int64(len(r.file)) {
			return nil, errTruncated
		}
		out[i] = r.file[from:to]
	}
	return out, nil
}

func (r *ifdReader) readStrip(f *Frame) error {
	if bits := r.long(tagBitsPerSample); bits != bitsUncompressed {
		return fmt.Errorf("dng: uncompressed images of %d bits are not supported", bits)
	}
	strips, err := r.chunks(tagStripOffsets, tagStripByteCounts, 1)
	if err != nil {
		return err
	}
	if copy(f.Data, strips[0]) != len(f.Data) {
		return errTruncated
	}
	return nil
}

func (r *ifdReader) readTiles(f *Frame) error {
	t := tiling{r.long(tagTileWidth), r.long(tagTileLength)}
	if t.width <= 0 || t.height <= 0 || t.width > maxReadPixels/t.height {
		return fmt.Errorf("dng: bad tile size %dx%d", t.width, t.height)
	}
	tiles, err := r.chunks(tagTileOffsets, tagTileByteCounts, t.count(f))
	if err != nil {
		return err
	}
	table := r.numbers(tagLinearizationTable)
	return inParallel(len(tiles), func(i int) error {
		samples, err := decodeJPEG(tiles[i], t)
		if err != nil {
			return fmt.Errorf("dng: decoding tile %d: %w", i, err)
		}
		t.store(f, i, samples, table)
		return nil
	})
}

// decodeJPEG decodes a tile of either kind. The JPEG may have other
// dimensions than the tile, as long as it has as many samples (dct.go).
func decodeJPEG(data []byte, t tiling) ([]uint16, error) {
	lossless, err := isLossless(data)
	if err != nil {
		return nil, err
	}
	var samples []uint16
	if lossless {
		img, err := ljpeg.Decode(data)
		if err != nil {
			return nil, err
		}
		samples = img.Samples
	} else {
		img, err := dctjpeg.Decode(data)
		if err != nil {
			return nil, err
		}
		samples = img.Samples
	}
	if len(samples) != t.width*t.height {
		return nil, fmt.Errorf("it has %d samples, want %d", len(samples), t.width*t.height)
	}
	return samples, nil
}

// isLossless tells the two kinds of JPEG apart by their frame header.
func isLossless(data []byte) (bool, error) {
	lossless := false
	_, err := jpegbits.Segments(data, func(s jpegbits.Segment) error {
		lossless = lossless || s.Marker == jpegbits.MarkerSOF3
		return nil
	})
	return lossless, err
}

// store writes tile i into f through table, unless that is empty. Tiles do
// not overlap, so it may run in parallel.
func (t tiling) store(f *Frame, i int, samples []uint16, table []float64) {
	x0, y0 := t.origin(f, i)
	for y := range min(t.height, f.Height-y0) {
		for x := range min(t.width, f.Width-x0) {
			v := samples[y*t.width+x]
			if len(table) > 0 {
				v = uint16(table[min(int(v), len(table)-1)])
			}
			le.PutUint16(f.Data[((y0+y)*f.Width+x0+x)*bytesPerSample:], v)
		}
	}
}

// inParallel calls work for 0..n on every core and returns the errors.
func inParallel(n int, work func(i int) error) error {
	errs := make([]error, n)
	next := make(chan int)
	var wg sync.WaitGroup
	for range runtime.NumCPU() {
		wg.Go(func() {
			for i := range next {
				errs[i] = work(i)
			}
		})
	}
	for i := range n {
		next <- i
	}
	close(next)
	wg.Wait()
	return errors.Join(errs...)
}
