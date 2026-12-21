package transrate

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"sync/atomic"

	"rawconv/internal/prr"
)

// Passthrough counts tiles that went through the transcoder unchanged.
type Passthrough struct {
	Tiles int
	// SameBytes is how many tiles also came out as the same bytes. A
	// recorder may end a tile differently, so this can be less than Tiles.
	SameBytes int
}

// CheckPassthrough requantises every tile of pkt to its own scale, codes it
// and decodes it again. Any coefficient that changes is an error.
func CheckPassthrough(ctx context.Context, pool *Pool, pkt []byte) (Passthrough, error) {
	f, err := prr.ParseFrame(pkt)
	if err != nil {
		return Passthrough{}, err
	}
	var same atomic.Int64
	err = pool.forTiles(ctx, len(f.Tiles), func(from, to int) error {
		var source, requantized, decoded prr.Coefficients
		for i := from; i < to; i++ {
			t := f.Tiles[i]
			if err := t.Decode(&source); err != nil {
				return fmt.Errorf("tile %d: %w", i, err)
			}
			newRequantizer(source.Scale, source.Scale).applyTile(f, &requantized, &source)
			data, err := t.Encode(&requantized)
			if err != nil {
				return fmt.Errorf("tile %d: %w", i, err)
			}
			if bytes.Equal(data, t.Data) {
				same.Add(1)
			}
			t.Data = data
			if err := t.Decode(&decoded); err != nil {
				return fmt.Errorf("tile %d, coded again: %w", i, err)
			}
			if !equal(&source, &decoded) {
				return fmt.Errorf("tile %d at (%d, %d): coefficients changed", i, t.X, t.Y)
			}
		}
		return nil
	})
	return Passthrough{Tiles: len(f.Tiles), SameBytes: int(same.Load())}, err
}

func equal(a, b *prr.Coefficients) bool {
	return a.Scale == b.Scale && slices.EqualFunc(a.Components[:], b.Components[:],
		func(x, y []int32) bool { return slices.Equal(x, y) })
}
