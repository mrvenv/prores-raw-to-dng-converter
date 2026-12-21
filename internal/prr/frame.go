// The frame and tile layout is ported from FFmpeg's ProRes RAW decoder,
// libavcodec/prores_raw.c (9.0.2), LGPL 2.1 or later:
//
//	Copyright (c) 2023-2025 Paul B Mahol
//	Copyright (c) 2025 Lynne

package prr

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// Frame layout (decode_frame).
const (
	// tileHeight and tileUnit are the size in sensels of the smallest tile.
	tileHeight = 16
	tileUnit   = 16
	// maxTileAlign is the largest log2 of a tile's width in tileUnits.
	maxTileAlign = 4
	// tableEntrySize is the size of a tile's entry in the size table.
	tableEntrySize = 2
	maxVersion     = 1
)

// Header flags and the optional fields they announce, in this order.
const (
	flagQuantMatrix  = 1 << 0
	tileAlignShift   = 1
	tileAlignMask    = 0x7
	flagLinearCurve  = 1 << 4
	quantMatrixSize  = blockCoeffs
	curvePoints      = 8
	linearCurveSize  = curvePoints * 2
	flatQuantisation = 1
)

// Tile header (decode_tile): its length in the upper bits of the first
// byte, the scale, then the sizes of the first three components.
const (
	tileLengthShift   = 3
	tileScaleOffset   = 1
	tileSizesOffset   = 2
	tileHeaderSize    = 8
	componentSizeSize = 2
	// Components is how many a tile has: one per place in the CFA quad.
	Components = 4
)

// componentPlace is each component's place in the CFA quad in the order the
// tile stores them: bit 0 is the column, bit 1 the row.
var componentPlace = [Components]int{2, 1, 3, 0}

// MaxScale is the coarsest quantisation scale a tile header can hold.
const MaxScale = math.MaxUint8

// defaultCurve is the linearisation curve of a frame that carries none.
var defaultCurve = [curvePoints]uint16{0, 512, 1024, 2048, 4096, 8192, 16384, 32768}

// Frame is a ProRes RAW packet taken apart into tiles, without decoding
// them.
type Frame struct {
	Header Header
	// QuantMatrix is the quantisation step of every coefficient, row by
	// row, before a tile's scale.
	QuantMatrix [quantMatrixSize]uint8
	Tiles       []Tile

	curve [curvePoints]uint16
	// head is everything before the tile size table, tail everything after
	// the last tile: the maker's own metadata and padding.
	head, tail []byte
}

// Tile is one independently coded part of a frame.
type Tile struct {
	// X and Y are its corner in sensels, Blocks the 8x8 blocks of each of
	// its components, side by side.
	X, Y, Blocks int
	Data         []byte
}

var errTruncated = errors.New("prr: packet is cut short")

// ParseFrame takes pkt apart. The frame refers to pkt's memory.
func ParseFrame(pkt []byte) (*Frame, error) {
	h, err := ParseHeader(pkt)
	if err != nil {
		return nil, err
	}
	be := binary.BigEndian
	if size := be.Uint32(pkt); uint64(size) != uint64(len(pkt)) {
		return nil, fmt.Errorf("prr: packet says it has %d bytes, not %d", size, len(pkt))
	}
	if h.Version > maxVersion {
		return nil, fmt.Errorf("prr: unknown stream version %d", h.Version)
	}
	f := &Frame{Header: h, curve: defaultCurve}
	tablePos := headerStart + int(be.Uint16(pkt[headerStart:]))
	f.head = pkt[:tablePos]
	if err := f.parseOptional(pkt[minHeaderBytes:max(tablePos, minHeaderBytes)]); err != nil {
		return nil, err
	}
	align := h.Flags >> tileAlignShift & tileAlignMask
	if align > maxTileAlign {
		return nil, fmt.Errorf("prr: unknown tile alignment %d", align)
	}
	f.layOutTiles(align)

	pos := tablePos + len(f.Tiles)*tableEntrySize
	if pos > len(pkt) {
		return nil, errTruncated
	}
	for i := range f.Tiles {
		size := int(be.Uint16(pkt[tablePos+i*tableEntrySize:]))
		if size > len(pkt)-pos {
			return nil, errTruncated
		}
		f.Tiles[i].Data = pkt[pos : pos+size]
		pos += size
	}
	f.tail = pkt[pos:]
	return f, nil
}

// parseOptional reads the header fields that the flags announce.
func (f *Frame) parseOptional(b []byte) error {
	for i := range f.QuantMatrix {
		f.QuantMatrix[i] = flatQuantisation
	}
	if f.Header.Flags&flagQuantMatrix != 0 {
		if len(b) < quantMatrixSize {
			return errTruncated
		}
		copy(f.QuantMatrix[:], b)
		b = b[quantMatrixSize:]
	}
	if f.Header.Flags&flagLinearCurve != 0 {
		if len(b) < linearCurveSize {
			return errTruncated
		}
		for i := range f.curve {
			f.curve[i] = binary.BigEndian.Uint16(b[2*i:])
		}
	}
	return nil
}

// layOutTiles covers the frame with tiles 1<<align units wide. The rest of
// a row that is too narrow for one gets halves, quarters and so on.
func (f *Frame) layOutTiles(align int) {
	columns := (f.Header.Width + tileUnit - 1) / tileUnit
	rows := (f.Header.Height + tileHeight - 1) / tileHeight
	for y := range rows {
		x := 0
		for width := 1 << align; x < columns; width >>= 1 {
			for ; x+width <= columns; x += width {
				f.Tiles = append(f.Tiles, Tile{X: x * tileUnit, Y: y * tileHeight, Blocks: width})
			}
		}
	}
}

// Overhead is how many bytes of the packet are not tiles.
func (f *Frame) Overhead() int { return len(f.head) + len(f.Tiles)*tableEntrySize + len(f.tail) }

// MaxScale is the coarsest scale f's tiles can take: a quantisation step is
// 16 bits wide in the decoder.
func (f *Frame) MaxScale() int {
	coarsest := 1
	for _, step := range f.QuantMatrix {
		coarsest = max(coarsest, int(step))
	}
	return min(MaxScale, math.MaxInt16/coarsest)
}

// WithTiles is the packet with each tile's data replaced; tiles come in the
// order of f.Tiles. All other bytes stay, the size fields are updated.
func (f *Frame) WithTiles(tiles [][]byte) ([]byte, error) {
	if len(tiles) != len(f.Tiles) {
		return nil, fmt.Errorf("prr: %d tiles for a frame of %d", len(tiles), len(f.Tiles))
	}
	size := f.Overhead()
	for _, t := range tiles {
		size += len(t)
	}
	be := binary.BigEndian
	pkt := make([]byte, 0, size)
	pkt = append(pkt, f.head...)
	for i, t := range tiles {
		if len(t) > math.MaxUint16 {
			return nil, fmt.Errorf("prr: tile %d is too large: %d bytes", i, len(t))
		}
		pkt = be.AppendUint16(pkt, uint16(len(t)))
	}
	for _, t := range tiles {
		pkt = append(pkt, t...)
	}
	pkt = append(pkt, f.tail...)
	be.PutUint32(pkt, uint32(size))
	return pkt, nil
}

// Coefficients are the quantised coefficients of a tile.
type Coefficients struct {
	// Scale times the frame's QuantMatrix is the quantisation step.
	Scale int
	// Components hold 64 coefficients per block, in the order the tile
	// stores them: the DC of every block, then the next scan
	// position of every block, and so on.
	Components [Components][]int32
}

// Resize makes room for blocks blocks per component, reusing memory. The
// coefficients are undefined afterwards.
func (c *Coefficients) Resize(blocks int) {
	n := blocks * blockCoeffs
	for i := range c.Components {
		if cap(c.Components[i]) < n {
			c.Components[i] = make([]int32, n, maxBlocks*blockCoeffs)
		}
		c.Components[i] = c.Components[i][:n]
	}
}

// Decode reads the tile's coefficients into c, reusing its memory.
func (t Tile) Decode(c *Coefficients) error {
	header, parts, err := t.split()
	if err != nil {
		return err
	}
	c.Scale = int(header[tileScaleOffset])
	c.Resize(t.Blocks)
	for i, part := range parts {
		decodeComponent(part, c.Components[i])
	}
	return nil
}

// split separates the tile's header and components.
func (t Tile) split() (header []byte, parts [Components][]byte, err error) {
	if len(t.Data) < tileHeaderSize {
		return nil, parts, errTruncated
	}
	headerLen := int(t.Data[0] >> tileLengthShift)
	if headerLen < tileHeaderSize || headerLen > len(t.Data) {
		return nil, parts, fmt.Errorf("prr: bad tile header length %d", headerLen)
	}
	rest := t.Data[headerLen:]
	for i := range Components - 1 {
		size := int(binary.BigEndian.Uint16(t.Data[tileSizesOffset+i*componentSizeSize:]))
		if size > len(rest) {
			return nil, parts, errTruncated
		}
		parts[i], rest = rest[:size], rest[size:]
	}
	parts[Components-1] = rest // its size is not stored
	return t.Data[:headerLen], parts, nil
}

// HeaderSize is how many bytes the tile's own header takes.
func (t Tile) HeaderSize() int {
	if len(t.Data) == 0 {
		return 0
	}
	return int(t.Data[0] >> tileLengthShift)
}

// Encode is the tile's data with its coefficients replaced by c.
func (t Tile) Encode(c *Coefficients) ([]byte, error) {
	header, _, err := t.split()
	if err != nil {
		return nil, err
	}
	if c.Scale < 1 || c.Scale > MaxScale {
		return nil, fmt.Errorf("prr: scale %d is out of range", c.Scale)
	}
	out := make([]byte, 0, len(t.Data))
	out = append(out, header...)
	out[tileScaleOffset] = byte(c.Scale)
	for i, coeffs := range c.Components {
		start := len(out)
		if out, err = appendComponent(out, coeffs); err != nil {
			return nil, err
		}
		if i == Components-1 {
			break
		}
		size := len(out) - start
		if size > math.MaxUint16 {
			return nil, fmt.Errorf("prr: component %d is too large: %d bytes", i, size)
		}
		binary.BigEndian.PutUint16(out[tileSizesOffset+i*componentSizeSize:], uint16(size))
	}
	return out, nil
}
