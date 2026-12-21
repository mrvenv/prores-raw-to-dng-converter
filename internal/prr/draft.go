package prr

import (
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"sync"
)

// Draft is a small, quickly decoded picture of a frame, for playing a clip.
type Draft struct {
	Width, Height int
	// Sensels is how many sensels of the frame a pixel is wide and high.
	Sensels int
	// Pix holds red, green and blue samples, linear and with the black level,
	// as in the frame.
	Pix []uint16
}

// Sides of a draft's blocks. The first side*side scan positions are
// the frequencies such a block needs, so the rest of a tile is not even read.
const (
	DraftSmall = 2
	DraftLarge = 4
)

// blockSensels is the side of the area that the blocks of a tile's four
// components cover together.
const blockSensels = blockSide * cfaSide

// draftChannels are the samples of a draft's pixel.
const draftChannels = 3

// Draft decodes a picture with side by side pixels, DraftSmall or DraftLarge,
// for every 16 by 16 sensels.
func (f *Frame) Draft(ctx context.Context, side int) (*Draft, error) {
	if side != DraftSmall && side != DraftLarge {
		return nil, fmt.Errorf("prr: no draft with blocks of %d", side)
	}
	d := &Draft{
		Width: (f.Header.Width + blockSensels - 1) / blockSensels * side, Height: (f.Header.Height + blockSensels - 1) / blockSensels * side,
		Sensels: blockSensels / side,
	}
	d.Pix = make([]uint16, d.Width*d.Height*draftChannels)
	basis := newDraftBasis(side)
	return d, f.eachTile(ctx, func(t Tile, c *Coefficients) error {
		if err := t.decodeLowest(c, side*side); err != nil {
			return err
		}
		f.draftTile(t, c, basis, d)
		return nil
	})
}

// Decode is the whole picture as DecodeTile writes it.
func (f *Frame) Decode(ctx context.Context) ([]byte, error) {
	out := make([]byte, f.Header.Width*f.Header.Height*bytesPerSample)
	return out, f.eachTile(ctx, func(t Tile, c *Coefficients) error {
		if err := t.Decode(c); err != nil {
			return err
		}
		f.DecodeTile(t, c, out) // tiles do not overlap
		return nil
	})
}

// eachTile calls work for every tile, on all processors; c is memory to
// reuse.
func (f *Frame) eachTile(ctx context.Context, work func(t Tile, c *Coefficients) error) error {
	errs := make([]error, runtime.NumCPU())
	var wg sync.WaitGroup
	for w := range errs {
		wg.Go(func() { // each worker owns every len(errs)-th tile
			var c Coefficients
			for i := w; i < len(f.Tiles) && errs[w] == nil; i += len(errs) {
				if errs[w] = ctx.Err(); errs[w] == nil {
					errs[w] = work(f.Tiles[i], &c)
				}
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// decodeLowest is Decode for the first positions scan positions only.
func (t Tile) decodeLowest(c *Coefficients, positions int) error {
	header, parts, err := t.split()
	if err != nil {
		return err
	}
	c.Scale = int(header[tileScaleOffset])
	c.Resize(t.Blocks)
	for i, part := range parts {
		c.Components[i] = c.Components[i][:positions*t.Blocks]
		decodeComponent(part, c.Components[i], t.Blocks)
	}
	return nil
}

// draftBasis[x][u] is an inverse DCT of side points that keeps the scale of
// inverseDCT: a DC alone gives its own value.
type draftBasis [][]float32

func newDraftBasis(side int) draftBasis {
	basis := make(draftBasis, side)
	for x := range basis {
		basis[x] = make([]float32, side)
		for u := range basis[x] {
			norm := math.Sqrt2
			if u == 0 {
				norm = 1
			}
			basis[x][u] = float32(norm * math.Cos(float64((2*x+1)*u)*math.Pi/float64(2*side)))
		}
	}
	return basis
}

// draftTile adds a tile to d. The two green components are averaged.
func (f *Frame) draftTile(t Tile, c *Coefficients, basis draftBasis, d *Draft) {
	side := len(basis)
	left, top := t.X/d.Sensels, t.Y/d.Sensels
	var picture [Components][DraftLarge * DraftLarge]uint16
	for b := range t.Blocks {
		for i, coeffs := range c.Components {
			f.draftBlock(coeffs[b:], t.Blocks, c.Scale, basis, picture[componentPlace[i]][:side*side])
		}
		for i := range side * side {
			green := (uint32(picture[1][i]) + uint32(picture[2][i])) / 2
			at := ((top+i/side)*d.Width + left + b*side + i%side) * draftChannels
			d.Pix[at], d.Pix[at+1], d.Pix[at+2] = picture[0][i], uint16(green), picture[3][i]
		}
	}
}

// draftBlock transforms the block whose coefficients are every stride-th of
// coeffs.
func (f *Frame) draftBlock(coeffs []int32, stride, scale int, basis draftBasis, out []uint16) {
	side := len(basis)
	var block, rows [DraftLarge * DraftLarge]float32
	for p := range side * side {
		raster := int(scan[p])
		block[raster/blockSide*side+raster%blockSide] = float32(coeffs[p*stride] * int32(f.QuantMatrix[raster]) * int32(scale))
	}
	for v := range side {
		for x := range side {
			for u, k := range basis[x] {
				rows[v*side+x] += k * block[v*side+u]
			}
		}
	}
	for y := range side {
		for x := range side {
			sum := float32(levelShift)
			for v, k := range basis[y] {
				sum += k * rows[v*side+x]
			}
			out[y*side+x] = f.linear(uint32(min(max(sum, 0), maxCode)))
		}
	}
}
