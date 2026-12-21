package prr

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
)

// ErrCropGrid: a crop does not follow the tiles.
var ErrCropGrid = errors.New("prr: the crop does not follow the frame's tiles")

// Bounds is the whole coded frame.
func (h Header) Bounds() image.Rectangle { return image.Rect(0, 0, h.Width, h.Height) }

// Visible is what the camera means to be seen of the frame.
func (h Header) Visible() image.Rectangle {
	return image.Rect(h.CropLeft, h.CropTop, h.Width-h.CropRight, h.Height-h.CropBottom)
}

// Cropped is the header of the frame cut to r. Of the camera's own margins it
// keeps those on the sides that stay.
func (h Header) Cropped(r image.Rectangle) Header {
	keep := func(margin *int, side, edge int) {
		if side != edge {
			*margin = 0
		}
	}
	keep(&h.CropLeft, r.Min.X, 0)
	keep(&h.CropTop, r.Min.Y, 0)
	keep(&h.CropRight, r.Max.X, h.Width)
	keep(&h.CropBottom, r.Max.Y, h.Height)
	h.Width, h.Height = r.Dx(), r.Dy()
	return h
}

// tileAlign is the log2 of a full tile's width in tileUnits.
func (h Header) tileAlign() int { return h.Flags >> tileAlignShift & tileAlignMask }

// CropAround is the crop of the tile grid that comes closest to the given
// width and height with its middle where that of the visible frame is.
func (h Header) CropAround(width, height float64) image.Rectangle {
	seen := h.Visible()
	left, right := h.cropEdges()
	x0, x1 := closest(left, right, width, float64(seen.Min.X+seen.Max.X)/2)
	rows := steps(tileHeight, h.Height)
	y0, y1 := closest(rows, rows, height, float64(seen.Min.Y+seen.Max.Y)/2)
	return image.Rect(x0, y0, x1, y1)
}

// CanCrop reports whether r follows the tiles, so that Crop can cut there.
func (h Header) CanCrop(r image.Rectangle) bool {
	left, right := h.cropEdges()
	return !r.Empty() && slices.Contains(left, r.Min.X) && slices.Contains(right, r.Max.X) &&
		r.Min.Y%tileHeight == 0 && (r.Max.Y%tileHeight == 0 || r.Max.Y == h.Height)
}

// cropEdges are the columns a crop may start and end at. It starts at a full
// tile, as the narrow ones that fill up a row only come last.
func (h Header) cropEdges() (left, right []int) {
	full := tileUnit << h.tileAlign()
	f := Frame{Header: Header{Width: h.Width, Height: tileHeight}}
	f.layOutTiles(h.tileAlign())
	for _, t := range f.Tiles {
		if t.X%full == 0 {
			left = append(left, t.X)
		}
		right = append(right, min(t.X+t.Blocks*tileUnit, h.Width))
	}
	return left, right
}

// steps are the multiples of step up to end, and end.
func steps(step, end int) []int {
	var out []int
	for v := 0; v < end; v += step {
		out = append(out, v)
	}
	return append(out, end)
}

// closest picks a start and an end whose distance is closest to size. Being
// off the middle counts less than being off the size.
func closest(starts, ends []int, size, middle float64) (from, to int) {
	const middleWeight = 0.25
	best := math.Inf(1)
	for _, a := range starts {
		for _, b := range ends {
			if b <= a {
				continue
			}
			off := math.Abs(float64(b-a)-size) + middleWeight*math.Abs(float64(a+b)/2-middle)
			if off < best {
				best, from, to = off, a, b
			}
		}
	}
	return from, to
}

// Crop cuts the frame in pkt to r without decoding it: the tiles outside r
// are left out, those inside stay as they are. r has to follow the tiles.
func Crop(pkt []byte, r image.Rectangle) ([]byte, error) {
	f, err := ParseFrame(pkt)
	if err != nil {
		return nil, err
	}
	if r == f.Header.Bounds() {
		return pkt, nil
	}
	if r.Empty() || !r.In(f.Header.Bounds()) {
		return nil, fmt.Errorf("prr: a crop to %v of a frame of %dx%d", r, f.Header.Width, f.Header.Height)
	}
	h := f.Header.Cropped(r)
	cut := &Frame{Header: h, head: append([]byte{}, f.head...), tail: f.tail}
	be := binary.BigEndian
	be.PutUint16(cut.head[widthOffset:], uint16(h.Width))
	be.PutUint16(cut.head[heightOffset:], uint16(h.Height))
	copy(cut.head[cropOffset:], []byte{byte(h.CropLeft), byte(h.CropRight), byte(h.CropTop), byte(h.CropBottom)})
	cut.layOutTiles(h.tileAlign())
	type place struct{ x, y, blocks int }
	source := make(map[place][]byte, len(f.Tiles))
	for _, t := range f.Tiles {
		source[place{t.X, t.Y, t.Blocks}] = t.Data
	}
	tiles := make([][]byte, len(cut.Tiles))
	for i, t := range cut.Tiles {
		data, ok := source[place{t.X + r.Min.X, t.Y + r.Min.Y, t.Blocks}]
		if !ok {
			return nil, fmt.Errorf("%w: %v", ErrCropGrid, r)
		}
		tiles[i] = data
	}
	return cut.WithTiles(tiles)
}
