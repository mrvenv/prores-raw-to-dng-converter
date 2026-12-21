// Ported from FFmpeg 9.1, LGPL 2.1 or later: libavcodec/prores_raw.c,
// libavcodec/proresdsp.c and libavcodec/simple_idct_template.c.
//
//	Copyright (c) 2001 Michael Niedermayer
//	Copyright (c) 2023-2025 Paul B Mahol
//	Copyright (c) 2025 Lynne

package prr

import (
	"encoding/binary"
	"math"
)

// scan is the raster position of each scan position
// (ff_prores_interlaced_scan).
var scan = [blockCoeffs]uint8{
	0, 8, 1, 9, 16, 24, 17, 25,
	2, 10, 3, 11, 18, 26, 19, 27,
	32, 40, 33, 34, 41, 48, 56, 49,
	42, 35, 43, 50, 57, 58, 51, 59,
	4, 12, 5, 6, 13, 20, 28, 21,
	14, 7, 15, 22, 29, 36, 44, 37,
	30, 23, 31, 38, 45, 52, 60, 53,
	46, 39, 47, 54, 61, 62, 55, 63,
}

// Step is the quantisation step at a scan position, before a tile's scale.
func (f *Frame) Step(scanPosition int) int { return int(f.QuantMatrix[scan[scanPosition]]) }

// Inverse DCT constants: cos(i*pi/16)*sqrt(2) in 14-bit fixed point, and
// the scaling of its two passes (simple_idct_template.c, 16 bits).
const (
	w1, w2, w3, w4, w5, w6, w7 = 22725, 21407, 19265, 16384, 12873, 8867, 4520

	rowShift = 13
	colShift = 15
)

// Conversion of the inverse DCT's output to samples (proresdsp.c).
const (
	// levelShift moves the middle of the signed range to that of the
	// unsigned one.
	levelShift = 1 << 15
	maxCode    = 1<<16 - 1
	// segmentBits is the length of a linearisation curve segment, log2.
	segmentBits = 13

	bytesPerSample = 2
	cfaSide        = 2
)

// DecodeTile writes the sensels of tile t, whose coefficients are c, into
// out: the whole frame as 16-bit little-endian RGGB, linear, as FFmpeg's
// decoder gives it. It serves the preview; transcoding needs no sensels.
func (f *Frame) DecodeTile(t Tile, c *Coefficients, out []byte) {
	for i, coeffs := range c.Components {
		x, y := t.X+componentPlace[i]&1, t.Y+componentPlace[i]>>1
		for b := range t.Blocks {
			var block [blockCoeffs]int32
			for p, raster := range scan {
				block[raster] = coeffs[p*t.Blocks+b]
			}
			for r := range block {
				v := block[r] * int32(f.QuantMatrix[r]) * int32(c.Scale)
				block[r] = min(max(v, math.MinInt16), math.MaxInt16)
			}
			inverseDCT(&block)
			f.putBlock(&block, x+b*blockSide*cfaSide, y, out)
		}
	}
}

// putBlock linearises a block and stores it on every second sensel from
// (x, y) on, leaving out what lies past the edge of the frame.
func (f *Frame) putBlock(block *[blockCoeffs]int32, x, y int, out []byte) {
	for i, v := range block {
		sx, sy := x+i%blockSide*cfaSide, y+i/blockSide*cfaSide
		if sx >= f.Header.Width || sy >= f.Header.Height {
			continue
		}
		code := uint32(min(max(v+levelShift, 0), maxCode))
		binary.LittleEndian.PutUint16(out[(sy*f.Header.Width+sx)*bytesPerSample:], f.linear(code))
	}
}

// linear applies the frame's linearisation curve to a 16-bit code. The
// curve's end point is 1<<16, which wraps to 0 in 16 bits; so does the slope.
func (f *Frame) linear(code uint32) uint16 {
	const half, mask = 1 << (segmentBits - 1), 1<<segmentBits - 1
	segment := code >> segmentBits
	from, to := uint32(f.curve[segment]), uint32(0)
	if segment+1 < curvePoints {
		to = uint32(f.curve[segment+1])
	}
	return uint16(min((from<<segmentBits+(to-from)&maxCode*(code&mask)+half)>>segmentBits, maxCode))
}

// Linear is the sample, black level included, that a code of the
// linearisation curve stands for, and how many codes a unit of light takes
// there. Codes past either end count as the end.
func (f *Frame) Linear(code float64) (sample, slope float64) {
	code = min(max(code, 0), maxCode)
	segment := int(code) >> segmentBits
	from, to := float64(f.curve[segment]), float64(maxCode+1)
	if segment+1 < curvePoints {
		to = float64(f.curve[segment+1])
	}
	const length = 1 << segmentBits
	width := max(to-from, 1) // a curve may stand still
	return from + (code-float64(segment*length))/length*width, length / width
}

// inverseDCT transforms a dequantised block in place: rows, then columns.
func inverseDCT(b *[blockCoeffs]int32) {
	for i := 0; i < blockCoeffs; i += blockSide {
		inversePass(b, i, 1, rowShift)
	}
	for i := range blockSide {
		inversePass(b, i, blockSide, colShift)
	}
}

// inversePass is one eight-point inverse DCT over b[at], b[at+stride] and so
// on, divided by 1<<shift. Overflow wraps, as in the original.
func inversePass(b *[blockCoeffs]int32, at, stride int, shift uint) {
	var c [blockSide]int32
	for i := range c {
		c[i] = b[at+i*stride]
	}
	even := c[0]*w4 + 1<<(shift-1)
	a0 := even + w2*c[2] + w4*c[4] + w6*c[6]
	a1 := even + w6*c[2] - w4*c[4] - w2*c[6]
	a2 := even - w6*c[2] - w4*c[4] + w2*c[6]
	a3 := even - w2*c[2] + w4*c[4] - w6*c[6]
	b0 := w1*c[1] + w3*c[3] + w5*c[5] + w7*c[7]
	b1 := w3*c[1] - w7*c[3] - w1*c[5] - w5*c[7]
	b2 := w5*c[1] - w1*c[3] + w7*c[5] + w3*c[7]
	b3 := w7*c[1] - w5*c[3] + w3*c[5] - w1*c[7]
	for i, v := range [blockSide]int32{a0 + b0, a1 + b1, a2 + b2, a3 + b3, a3 - b3, a2 - b2, a1 - b1, a0 - b0} {
		b[at+i*stride] = v >> shift
	}
}
