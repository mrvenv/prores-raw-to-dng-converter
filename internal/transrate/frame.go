// Package transrate makes ProRes RAW frames smaller without decoding them
// to pixels: it reads the quantised DCT coefficients, quantises them more
// coarsely and codes them again. How coarsely is decided per tile by
// Lagrangian rate-distortion optimisation.
package transrate

import (
	"context"
	"fmt"
	"math"

	"rawconv/internal/prr"
)

// option is one way to store a tile.
type option struct {
	scale int
	size  int
	// distortion is what is lost of the source, as the Tuning counts it.
	distortion float64
}

// Frame is a frame with its tiles measured at the scales worth trying.
type Frame struct {
	source  *prr.Frame
	tuning  Tuning
	options [][]option // per tile; the first keeps it as it is
}

// Goal is what a frame is measured for.
type Goal struct {
	// Budget is about how many bytes the frame may take.
	Budget int
	Tuning Tuning
}

// Measuring a tile at every scale takes most of the time, and near a given
// size only a few scales are ever picked. So one tile in surveyStep is
// measured at all of them first; the others only at the scales that those
// pick when lambda is within lambdaMargin times what the size calls for.
const (
	surveyStep   = 8
	lambdaMargin = 4
)

// Analyze measures the frame in packet pkt, whose memory it keeps using,
// for goal. Fit still works for any other budget that is no smaller than the
// result's smallest size.
func Analyze(ctx context.Context, pool *Pool, pkt []byte, goal Goal) (*Frame, error) {
	source, err := prr.ParseFrame(pkt)
	if err != nil {
		return nil, err
	}
	f := &Frame{source: source, tuning: goal.Tuning, options: make([][]option, len(source.Tiles))}
	inSurvey := func(i int) bool { return i%surveyStep == 0 }
	if err := f.measureTiles(ctx, pool, inSurvey, nil); err != nil {
		return nil, err
	}
	scales := f.surveyedScales(goal.Budget)
	rest := func(i int) bool { return !inSurvey(i) }
	if err := f.measureTiles(ctx, pool, rest, scales); err != nil {
		return nil, err
	}
	if f.choose(maxLambda).Size <= goal.Budget {
		return f, nil
	}
	// The survey was not like the rest of the frame; leave no scale out.
	return f, f.measureTiles(ctx, pool, rest, nil)
}

// measureTiles fills the options of the tiles that include picks, at the
// given scales or, if there are none, at all.
func (f *Frame) measureTiles(ctx context.Context, pool *Pool, include func(int) bool, scales map[int]bool) error {
	return pool.forTiles(ctx, len(f.source.Tiles), func(from, to int) error {
		m := measurer{frame: f.source, only: scales, weigher: weigher{tuning: f.tuning}}
		for i := from; i < to; i++ {
			if !include(i) {
				continue
			}
			options, err := m.measure(f.source.Tiles[i])
			if err != nil {
				return fmt.Errorf("tile %d: %w", i, err)
			}
			f.options[i] = options
		}
		return nil
	})
}

// surveyedScales are the scales that the tiles measured so far pick when
// they take their part of budget, or somewhat more or less.
func (f *Frame) surveyedScales(budget int) map[int]bool {
	survey := &Frame{source: &prr.Frame{}}
	var measured, all int
	for i, options := range f.options {
		all += len(f.source.Tiles[i].Data)
		if options != nil {
			survey.options = append(survey.options, options)
			measured += len(f.source.Tiles[i].Data)
		}
	}
	part := float64(measured) / float64(max(all, 1))
	lambda, _ := survey.fit(int(float64(budget-f.source.Overhead()) * part))
	scales := map[int]bool{}
	for _, l := range []float64{lambda / lambdaMargin, lambda, lambda * lambdaMargin} {
		for i, pick := range survey.choose(l).picks {
			scales[survey.options[i][pick].scale] = true
		}
	}
	return scales
}

// measurer measures tiles one after another, reusing its memory.
type measurer struct {
	frame *prr.Frame
	// only are the scales to try; nil tries all.
	only             map[int]bool
	source, coarse   prr.Coefficients
	quantizers       []*requantizer
	quantizersForOld int
	weigher          weigher
}

func (m *measurer) measure(t prr.Tile) ([]option, error) {
	if err := t.Decode(&m.source); err != nil {
		return nil, err
	}
	if m.source.Scale != m.quantizersForOld {
		m.quantizers = m.quantizers[:0]
		for _, scale := range scalesFor(m.source.Scale, m.frame.MaxScale()) {
			if m.only == nil || m.only[scale] {
				m.quantizers = append(m.quantizers, newRequantizer(m.source.Scale, scale))
			}
		}
		m.quantizersForOld = m.source.Scale
	}
	tuned := !m.weigher.tuning.isPlain()
	if tuned {
		m.weigher.prepare(m.frame, &m.source)
	}
	options := make([]option, 1, 1+len(m.quantizers))
	options[0] = option{scale: m.source.Scale, size: len(t.Data)}
	for _, q := range m.quantizers {
		o := option{scale: int(q.to), size: t.HeaderSize(), distortion: q.applyTile(m.frame, &m.coarse, &m.source)}
		if tuned {
			o.distortion = m.weigher.distortion(m.frame, &m.coarse, &m.source)
		}
		for _, component := range m.coarse.Components {
			o.size += prr.ComponentSize(component)
		}
		options = append(options, o)
	}
	return options, nil
}

// Choice is a scale for every tile of a frame.
type Choice struct {
	picks []int // index into the tile's options
	// Size is the packet's exact size.
	Size int
	// Distortion is what all tiles lose, as the Tuning counts it.
	Distortion float64
}

// choose minimises distortion + lambda*bits in every tile.
func (f *Frame) choose(lambda float64) Choice {
	c := Choice{picks: make([]int, len(f.options)), Size: f.source.Overhead()}
	for i, options := range f.options {
		best, bestCost := 0, math.Inf(1)
		for j, o := range options {
			if cost := o.distortion + lambda*float64(o.size*bitsPerByte); cost < bestCost {
				best, bestCost = j, cost
			}
		}
		c.picks[i] = best
		c.Size += options[best].size
		c.Distortion += options[best].distortion
	}
	return c
}

// Range of the search for lambda: the distortion a bit is worth. At the
// largest every tile takes its smallest option.
const (
	minLambda = 1e-3
	maxLambda = 1e12
	// lambdaSteps halve the range, in log scale, to about a millionth.
	lambdaSteps = 40
)

// Fit is the best choice that takes at most budget bytes, or the smallest
// possible one when none does.
func (f *Frame) Fit(budget int) Choice {
	_, c := f.fit(budget)
	return c
}

// fit is Fit, along with the lambda that leads to the choice.
func (f *Frame) fit(budget int) (float64, Choice) {
	if c := f.choose(0); c.Size <= budget {
		return 0, c
	}
	best := f.choose(maxLambda)
	if best.Size > budget {
		return maxLambda, best
	}
	low, high := math.Log(minLambda), math.Log(maxLambda)
	for range lambdaSteps {
		middle := (low + high) / 2
		if c := f.choose(math.Exp(middle)); c.Size <= budget {
			best, high = c, middle
		} else {
			low = middle
		}
	}
	return math.Exp(high), best
}

// Restore decodes the frame as c stores it to sensels: 16-bit little-endian
// RGGB, linear. It serves the preview.
func (f *Frame) Restore(ctx context.Context, pool *Pool, c Choice) ([]byte, error) {
	const bytesPerSensel = 2
	h := f.source.Header
	out := make([]byte, h.Width*h.Height*bytesPerSensel)
	err := pool.forTiles(ctx, len(c.picks), func(from, to int) error {
		var source, coarse prr.Coefficients
		for i := from; i < to; i++ {
			t := f.source.Tiles[i]
			if err := t.Decode(&source); err != nil {
				return fmt.Errorf("tile %d: %w", i, err)
			}
			newRequantizer(source.Scale, f.options[i][c.picks[i]].scale).applyTile(f.source, &coarse, &source)
			f.source.DecodeTile(t, &coarse, out) // tiles do not overlap
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Encode is the frame's packet with every tile stored as c says.
func (f *Frame) Encode(ctx context.Context, pool *Pool, c Choice) ([]byte, error) {
	tiles := make([][]byte, len(f.source.Tiles))
	err := pool.forTiles(ctx, len(tiles), func(from, to int) error {
		var source, coarse prr.Coefficients
		for i := from; i < to; i++ {
			t, picked := f.source.Tiles[i], f.options[i][c.picks[i]]
			if c.picks[i] == 0 {
				tiles[i] = t.Data
				continue
			}
			if err := t.Decode(&source); err != nil {
				return fmt.Errorf("tile %d: %w", i, err)
			}
			newRequantizer(source.Scale, picked.scale).applyTile(f.source, &coarse, &source)
			data, err := t.Encode(&coarse)
			if err != nil {
				return fmt.Errorf("tile %d: %w", i, err)
			}
			tiles[i] = data
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return f.source.WithTiles(tiles)
}
