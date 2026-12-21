// Ported from FFmpeg's ProRes RAW decoder, libavcodec/prores_raw.c (9.0.2):
//
//	Copyright (c) 2023-2025 Paul B Mahol
//	Copyright (c) 2025 Lynne
//
// FFmpeg is free software under the GNU Lesser General Public License 2.1 or
// later; this port is distributed under rawconv's GPL 3.0, which the LGPL
// allows. The encoder side is rawconv's own, the inverse of that decoder.

package prr

import "math/bits"

// A codebook writes small values as Rice codes and larger ones as
// exponential Golomb codes. Which codebook comes next depends on the value
// just coded.
type codebook struct {
	// switchBits is the longest run of leading zeros that is still a Rice
	// code.
	switchBits uint
	riceOrder  uint
	expOrder   uint
	// lengths are the code lengths of the smallest values, by far the most
	// frequent ones.
	lengths [cachedLengths]uint8
}

const (
	cachedLengths = 256
	// codeWindow is the longest code the decoder can read, in bits.
	codeWindow = 32
	// maxValue is the largest value a code can carry: the decoder keeps
	// values in 16 bits.
	maxValue = 1<<16 - 1
)

// Fields of a packed codebook, as FFmpeg's tables hold them.
const (
	packedSwitchShift = 8
	packedExpShift    = 4
	packedOrderMask   = 0xf
)

// Codebooks that start a component, packed; decode_comp has them as decimal
// literals.
const (
	packedFirstDC  = 700
	packedSecondDC = 100
	packedFirstAC  = 49
	packedFirstRun = 0
	packedFirstLen = 66
)

// Codebooks by the value coded before, packed; the last entry holds for
// every larger value (ff_prores_raw_{dc,ac,rn,ln}_cb).
var (
	packedDC = []uint16{
		0x010, 0x021, 0x032, 0x033, 0x033, 0x033, 0x044, 0x044, 0x044, 0x044, 0x044, 0x044, 0x076,
	}
	packedAC = []uint16{
		0x000, 0x211, 0x111, 0x111, 0x222, 0x222, 0x222, 0x122, 0x122, 0x122,
		0x233, 0x233, 0x233, 0x233, 0x233, 0x233, 0x233, 0x233, 0x133, 0x133,
		0x244, 0x244, 0x244, 0x244, 0x244, 0x244, 0x244, 0x244, 0x244, 0x244, 0x244,
		0x244, 0x244, 0x244, 0x244, 0x244, 0x244, 0x244, 0x244, 0x244, 0x244, 0x244,
		0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355,
		0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355,
		0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355,
		0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x355, 0x166,
	}
	packedRun = []uint16{
		0x200, 0x100, 0x000, 0x000, 0x211, 0x211, 0x111, 0x111, 0x011, 0x011, 0x021, 0x021, 0x222, 0x022,
		0x022, 0x022, 0x022, 0x022, 0x022, 0x022, 0x022, 0x022, 0x022, 0x022, 0x022, 0x032, 0x032, 0x044,
	}
	packedLen = []uint16{
		0x100, 0x111, 0x222, 0x222, 0x122, 0x122, 0x433, 0x433, 0x233, 0x233, 0x233, 0x233, 0x233, 0x233, 0x033,
	}
)

// The codebooks above, unpacked.
var (
	firstDC, secondDC           = unpack(packedFirstDC), unpack(packedSecondDC)
	firstAC, firstRun, firstLen = unpack(packedFirstAC), unpack(packedFirstRun), unpack(packedFirstLen)

	dcBooks, acBooks   = unpackAll(packedDC), unpackAll(packedAC)
	runBooks, lenBooks = unpackAll(packedRun), unpackAll(packedLen)
)

func unpack(packed uint16) *codebook {
	c := &codebook{
		switchBits: uint(packed >> packedSwitchShift),
		riceOrder:  uint(packed & packedOrderMask),
		expOrder:   uint(packed >> packedExpShift & packedOrderMask),
	}
	for v := range c.lengths {
		c.lengths[v] = uint8(c.codeLength(uint32(v)))
	}
	return c
}

func unpackAll(packed []uint16) []*codebook {
	books := make([]*codebook, len(packed))
	for i, p := range packed {
		books[i] = unpack(p)
	}
	return books
}

// after is the codebook that follows value v.
func after(books []*codebook, v uint32) *codebook {
	return books[min(int(v), len(books)-1)]
}

// firstExp is the smallest value with an exponential Golomb code.
func (c *codebook) firstExp() uint32 { return uint32(c.switchBits+1) << c.riceOrder }

// code is the code of v and its length in bits. A length over codeWindow
// means the codebook cannot write v.
func (c *codebook) code(v uint32) (code uint64, length uint) {
	if v < c.firstExp() {
		zeros := uint(v >> c.riceOrder)
		return 1<<c.riceOrder | uint64(v)&(1<<c.riceOrder-1), zeros + 1 + c.riceOrder
	}
	n := uint64(v-c.firstExp()) + 1<<c.expOrder
	significant := uint(bits.Len64(n))
	// The decoder knows the code's length from its leading zeros:
	// expOrder + 2*zeros - switchBits.
	zeros := significant - c.expOrder + c.switchBits
	return n, zeros + significant
}

func (c *codebook) codeLength(v uint32) uint {
	_, length := c.code(v)
	return length
}

// length is codeLength, looked up for small values.
func (c *codebook) length(v uint32) uint {
	if v < cachedLengths {
		return uint(c.lengths[v])
	}
	return c.codeLength(v)
}

// bitReader reads codes from a component, most significant bit first. Past
// the end it reads zeros.
type bitReader struct {
	data []byte
	pos  int // in bits
}

func (r *bitReader) left() int { return len(r.data)*8 - r.pos }

// atEnd reports whether only padding is left. No code starts with
// codeWindow zeros, so looking that far is enough.
func (r *bitReader) atEnd() bool { return r.peek() == 0 }

// peek is the next codeWindow bits.
func (r *bitReader) peek() uint32 {
	const windowBytes = 5 // codeWindow bits that start anywhere in a byte
	first := r.pos >> 3
	var window uint64
	if first+windowBytes <= len(r.data) {
		d := r.data[first : first+windowBytes]
		window = uint64(d[0])<<32 | uint64(d[1])<<24 | uint64(d[2])<<16 | uint64(d[3])<<8 | uint64(d[4])
	} else {
		for i := first; i < first+windowBytes; i++ {
			window <<= 8
			if i < len(r.data) {
				window |= uint64(r.data[i])
			}
		}
	}
	return uint32(window >> (8 - r.pos&7))
}

// bit reads one bit.
func (r *bitReader) bit() uint32 {
	b := r.peek() >> (codeWindow - 1)
	r.pos++
	return b
}

// value reads one code (get_value). Codes no encoder writes read as 0, as
// in FFmpeg.
func (r *bitReader) value(c *codebook) uint32 {
	window := r.peek()
	if window == 0 {
		return 0
	}
	zeros := uint(bits.LeadingZeros32(window))
	if zeros <= c.switchBits {
		length := zeros + 1 + c.riceOrder
		r.pos += int(length)
		low := window >> (codeWindow - length) & (1<<c.riceOrder - 1)
		return uint32(zeros)<<c.riceOrder + low
	}
	length := c.expOrder + 2*zeros - c.switchBits
	if length > codeWindow {
		return 0
	}
	r.pos += int(length)
	return (window>>(codeWindow-length) + c.firstExp() - 1<<c.expOrder) & maxValue
}

// bitWriter appends codes to buf, most significant bit first.
type bitWriter struct {
	buf     []byte
	pending uint64
	count   uint // bits in pending, under 8 between calls
}

func (w *bitWriter) write(code uint64, length uint) {
	w.pending = w.pending<<length | code
	w.count += length
	for w.count >= 8 {
		w.count -= 8
		w.buf = append(w.buf, byte(w.pending>>w.count))
	}
}

func (w *bitWriter) value(c *codebook, v uint32) { w.write(c.code(v)) }

// flush pads the last byte with zeros.
func (w *bitWriter) flush() {
	if w.count > 0 {
		w.write(0, 8-w.count)
	}
	w.pending = 0
}
