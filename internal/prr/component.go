// The decoder side is ported from FFmpeg's ProRes RAW decoder,
// libavcodec/prores_raw.c (9.1), LGPL 2.1 or later:
//
//	Copyright (c) 2023-2025 Paul B Mahol
//	Copyright (c) 2025 Lynne

package prr

import (
	"errors"
	"slices"
)

// Block layout.
const (
	blockSide   = 8
	blockCoeffs = blockSide * blockSide
	// maxBlocks is how many blocks a component of the widest tile has.
	maxBlocks = 16
	// dcRestart: the DC codebook starts over at every dcRestart-th block.
	dcRestart = 16
)

// errUnencodable: a coefficient is outside what the format can carry. The
// transcoder only makes coefficients smaller, so it never hits this.
var errUnencodable = errors.New("prr: coefficient out of range")

// decodeComponent reads the quantised coefficients of one component of
// blocks blocks into coeffs (decode_comp). They stay in the order of the
// stream: the DC of every block, then the next scan position of every block,
// and so on, so that a shorter coeffs takes the lowest frequencies.
func decodeComponent(data []byte, coeffs []int32, blocks int) {
	clear(coeffs)
	r := bitReader{data: data}
	decodeDC(&r, coeffs[:blocks])
	decodeAC(&r, coeffs, blocks)
}

func decodeDC(r *bitReader, dc []int32) {
	code := r.value(firstDC)
	value := int32(code>>1) ^ -int32(code&1)
	dc[0] = value
	negative := false
	for n := 1; n < len(dc) && r.left() > 0; n++ {
		book := after(dcBooks, (code+1)>>1)
		if n%dcRestart == 1 {
			book = secondDC
		}
		code = r.value(book)
		// An odd code turns the sign of the previous difference around.
		if code&1 == 1 {
			negative = !negative
		}
		diff := int32((code + 1) >> 1)
		if negative {
			diff = -diff
		}
		negative = diff < 0
		value += diff
		dc[n] = value
	}
}

// decodeAC reads the rest: alternately a run of non-zero coefficients and a
// run of zeros ended by a non-zero one. The stream stops after the last
// non-zero coefficient and pads its last byte with zeros. FFmpeg before 9.1
// reads that padding as up to three more coefficients of +1; every code holds a 1
// bit, so nothing but zeros means the end.
func decodeAC(r *bitReader, coeffs []int32, n int) {
	acBook, runBook, lenBook := firstAC, firstRun, firstLen
	level := func() int32 {
		v := r.value(acBook)
		acBook = after(acBooks, v)
		if r.bit() == 1 {
			return -int32(v + 1)
		}
		return int32(v + 1)
	}
	for !r.atEnd() {
		length := int(r.value(lenBook))
		for end := min(n+length, len(coeffs)); n < end && r.left() > 0; n++ {
			coeffs[n] = level()
		}
		if n >= len(coeffs) || r.atEnd() {
			return
		}
		run := r.value(runBook)
		runBook = after(runBooks, run)
		n += int(run) + 1
		if n >= len(coeffs) || r.left() <= 0 {
			return
		}
		coeffs[n] = level()
		lenBook = after(lenBooks, uint32(max(coeffs[n], -coeffs[n])-1))
		n++
	}
}

// symbols receives the codes of a component in stream order.
type symbols interface {
	value(book *codebook, v uint32)
	// signed is value followed by a sign bit.
	signed(book *codebook, v uint32, negative bool)
}

// signed writes a value and its sign.
func (w *bitWriter) signed(c *codebook, v uint32, negative bool) {
	w.value(c, v)
	sign := uint64(0)
	if negative {
		sign = 1
	}
	w.write(sign, 1)
}

// bitCounter measures codes without writing them.
type bitCounter struct{ bits int }

func (b *bitCounter) value(c *codebook, v uint32) { b.bits += int(c.length(v)) }

func (b *bitCounter) signed(c *codebook, v uint32, _ bool) { b.bits += int(c.length(v)) + 1 }

// ComponentSize is how many bytes the coefficients of one component take
// once encoded.
func ComponentSize(coeffs []int32) int {
	var count bitCounter
	encodeSymbols(&count, coeffs)
	return (count.bits + 7) / 8
}

// appendComponent encodes coeffs, laid out as decodeComponent leaves them,
// and appends them to buf.
func appendComponent(buf []byte, coeffs []int32) ([]byte, error) {
	if !encodable(coeffs) {
		return nil, errUnencodable
	}
	w := bitWriter{buf: buf}
	encodeSymbols(&w, coeffs)
	w.flush()
	return w.buf, nil
}

// encodable reports whether every coefficient fits a code the decoder reads
// back: half the 16-bit range, as DC differences take twice their size.
func encodable(coeffs []int32) bool {
	const limit = maxValue / 8
	return slices.Max(coeffs) <= limit && slices.Min(coeffs) >= -limit
}

// encodeSymbols is generic so that counting, the transcoder's inner loop,
// is not slowed down by interface calls.
func encodeSymbols[S symbols](s S, coeffs []int32) {
	blocks := len(coeffs) / blockCoeffs
	encodeDC(s, coeffs[:blocks])
	encodeAC(s, coeffs, blocks)
}

func encodeDC[S symbols](s S, dc []int32) {
	code := uint32(dc[0]<<1) ^ uint32(dc[0]>>31)
	s.value(firstDC, code)
	negative := false
	for n := 1; n < len(dc); n++ {
		book := after(dcBooks, (code+1)>>1)
		if n%dcRestart == 1 {
			book = secondDC
		}
		diff := dc[n] - dc[n-1]
		code = 0
		if diff != 0 {
			code = 2 * uint32(max(diff, -diff))
			if (diff < 0) != negative {
				code-- // odd: the sign turns around
			}
		}
		negative = diff < 0
		s.value(book, code)
	}
}

func encodeAC[S symbols](s S, coeffs []int32, n int) {
	acBook, runBook, lenBook := firstAC, firstRun, firstLen
	level := func(c int32) uint32 {
		v := uint32(max(c, -c) - 1)
		s.signed(acBook, v, c < 0)
		acBook = after(acBooks, v)
		return v
	}
	last := len(coeffs)
	for last > n && coeffs[last-1] == 0 {
		last--
	}
	coeffs = coeffs[:last] // the zeros after it are not written
	for n < last {
		end := n
		for end < last && coeffs[end] != 0 {
			end++
		}
		s.value(lenBook, uint32(end-n))
		for ; n < end; n++ {
			level(coeffs[n])
		}
		if n == last {
			return
		}
		for coeffs[end] == 0 { // ends: the last coefficient is not zero
			end++
		}
		run := uint32(end - n - 1)
		s.value(runBook, run)
		runBook = after(runBooks, run)
		lenBook = after(lenBooks, level(coeffs[end]))
		n = end + 1
	}
}
