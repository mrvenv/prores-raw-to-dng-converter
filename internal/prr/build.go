package prr

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// NewFrame makes an empty frame for h: no quantisation matrix, the default
// linearisation curve and tiles 1<<tileAlign units wide. Fill its tiles with
// EncodeTile and WithTiles. h.Version, h.Flags and h.BayerPattern are not
// used: the frame is version 0 and RGGB.
func NewFrame(h Header, tileAlign int) (*Frame, error) {
	switch {
	case h.Width <= 0 || h.Height <= 0 || h.Width > math.MaxUint16 || h.Height > math.MaxUint16 || h.Width%cfaSide+h.Height%cfaSide != 0:
		return nil, fmt.Errorf("prr: cannot store a frame of %dx%d", h.Width, h.Height)
	case tileAlign < 0 || tileAlign > maxTileAlign:
		return nil, fmt.Errorf("prr: unknown tile alignment %d", tileAlign)
	case len(h.Vendor) != widthOffset-vendorOffset:
		return nil, fmt.Errorf("prr: vendor %q is not four bytes long", h.Vendor)
	}
	h.Version, h.BayerPattern, h.Flags = 0, 0, tileAlign<<tileAlignShift
	f := &Frame{Header: h, curve: defaultCurve, head: h.bytes()}
	for i := range f.QuantMatrix {
		f.QuantMatrix[i] = flatQuantisation
	}
	f.layOutTiles(tileAlign)
	for i := range f.Tiles {
		f.Tiles[i].Data = make([]byte, tileHeaderSize)
		f.Tiles[i].Data[0] = tileHeaderSize << tileLengthShift
	}
	return f, nil
}

// bytes is the header as ParseHeader reads it, up to the optional fields.
// The packet's size is left empty.
func (h Header) bytes() []byte {
	b := make([]byte, minHeaderBytes)
	be := binary.BigEndian
	u16 := func(off, v int) { be.PutUint16(b[off:], uint16(v)) }
	f32 := func(off int, v float64) { be.PutUint32(b[off:], math.Float32bits(float32(v))) }
	copy(b[fourCCOffset:], frameFourCC)
	u16(headerStart, minHeaderBytes-headerStart)
	b[versionOffset] = byte(h.Version)
	copy(b[vendorOffset:widthOffset], h.Vendor)
	u16(widthOffset, h.Width)
	u16(heightOffset, h.Height)
	copy(b[cropOffset:], []byte{byte(h.CropLeft), byte(h.CropRight), byte(h.CropTop), byte(h.CropBottom)})
	u16(patternOffset, h.BayerPattern)
	u16(rangeOffset, h.SenselValueRange)
	f32(wbRedOffset, h.WBRed)
	f32(wbBlueOffset, h.WBBlue)
	for i, v := range h.ColorMatrix {
		f32(colorMatrixOffset+floatSize*i, v)
	}
	f32(gainOffset, h.Gain)
	u16(cctOffset, h.WBCCT)
	u16(flagsOffset, h.Flags)
	return b
}

var errPictureSize = errors.New("prr: the picture does not have the frame's size")

// EncodeTile is the data of tile t for a picture laid out as DecodeTile
// writes it, quantised by scale. Where a tile reaches past the edge of the
// picture the last sensels of the same colour are repeated.
func (f *Frame) EncodeTile(t Tile, picture []byte, scale int) ([]byte, error) {
	if len(picture) != f.Header.Width*f.Header.Height*bytesPerSample {
		return nil, errPictureSize
	}
	c := Coefficients{Scale: scale}
	c.Resize(t.Blocks)
	for i, coeffs := range c.Components {
		x, y := t.X+componentPlace[i]&1, t.Y+componentPlace[i]>>1
		for b := range t.Blocks {
			block := f.codes(picture, x+b*blockSide*cfaSide, y)
			forwardDCT(&block)
			for p, raster := range scan {
				step := float64(int(f.QuantMatrix[raster]) * scale)
				coeffs[p*t.Blocks+b] = int32(math.Round(block[raster] / step))
			}
		}
	}
	return t.Encode(&c)
}

// codes reads the block whose first sensel is at (x, y), the inverse of
// putBlock: values centred on zero, before linearisation.
func (f *Frame) codes(picture []byte, x, y int) [blockCoeffs]float64 {
	var block [blockCoeffs]float64
	for i := range block {
		sx := inside(x+i%blockSide*cfaSide, f.Header.Width)
		sy := inside(y+i/blockSide*cfaSide, f.Header.Height)
		v := binary.LittleEndian.Uint16(picture[(sy*f.Header.Width+sx)*bytesPerSample:])
		block[i] = f.code(v) - levelShift
	}
	return block
}

// inside moves a coordinate past the edge back to the last sensel of its
// colour; size is even.
func inside(v, size int) int {
	if v < size {
		return v
	}
	return size - cfaSide + v%cfaSide
}

// code undoes the linearisation curve: linear(code(v)) is v.
func (f *Frame) code(v uint16) float64 {
	segment := curvePoints - 1
	for segment > 0 && v < f.curve[segment] {
		segment--
	}
	from, to := float64(f.curve[segment]), float64(maxCode+1)
	if segment+1 < curvePoints {
		to = float64(f.curve[segment+1])
	}
	if to <= from {
		return float64(segment << segmentBits)
	}
	return min((float64(segment)+max(float64(v)-from, 0)/(to-from))*(1<<segmentBits), maxCode)
}

// dctBasis[u][x] is the eight-point DCT, scaled so that inverseDCT undoes
// two passes of it: a flat block's DC is its value.
var dctBasis = func() (basis [blockSide][blockSide]float64) {
	for u := range basis {
		norm := math.Sqrt2 / blockSide
		if u == 0 {
			norm = 1.0 / blockSide
		}
		for x := range basis[u] {
			basis[u][x] = norm * math.Cos(float64((2*x+1)*u)*math.Pi/(2*blockSide))
		}
	}
	return basis
}()

// forwardDCT transforms a block in place.
func forwardDCT(b *[blockCoeffs]float64) {
	for i := range blockSide {
		forwardPass(b, i*blockSide, 1)
	}
	for i := range blockSide {
		forwardPass(b, i, blockSide)
	}
}

// forwardPass is one eight-point DCT over b[at], b[at+stride] and so on.
func forwardPass(b *[blockCoeffs]float64, at, stride int) {
	var in [blockSide]float64
	for x := range in {
		in[x] = b[at+x*stride]
	}
	for u, basis := range dctBasis {
		var sum float64
		for x, v := range in {
			sum += v * basis[x]
		}
		b[at+u*stride] = sum
	}
}
