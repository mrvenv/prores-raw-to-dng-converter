package transrate

import (
	"context"
	"sync"
)

// tilesPerTask is how many tiles a goroutine takes at a time: enough to
// make starting it cheap.
const tilesPerTask = 64

// Pool bounds how many goroutines work on tiles at once, over all frames in
// progress.
type Pool struct{ slots chan struct{} }

// NewPool allows workers goroutines at a time.
func NewPool(workers int) *Pool { return &Pool{slots: make(chan struct{}, max(workers, 1))} }

// forTiles calls work for ranges that cover 0..n and returns the first
// error. work runs in parallel with itself.
func (p *Pool) forTiles(ctx context.Context, n int, work func(from, to int) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var wg sync.WaitGroup
	for from := 0; from < n && ctx.Err() == nil; from += tilesPerTask {
		select {
		case p.slots <- struct{}{}:
		case <-ctx.Done():
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-p.slots }()
			if err := work(from, min(from+tilesPerTask, n)); err != nil {
				cancel(err)
			}
		}()
	}
	wg.Wait()
	return context.Cause(ctx)
}
