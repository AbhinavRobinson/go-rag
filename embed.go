package main

import (
	"context"
	"fmt"
	"sync"
)

func embedAll(ctx context.Context, e Embedder, texts []string, batchSize, workers int) ([][]float32, error) {
	out := make([][]float32, len(texts)) // each batch has it's own slot

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	var wg sync.WaitGroup
	sem := make(chan struct{}, workers)

	for start := 0; start < len(texts); start += batchSize {
		end := min(start+batchSize, len(texts))

		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }() // return slot

			vecs, err := e.Embed(ctx, texts[start:end])
			if err != nil {
				cancel(fmt.Errorf("embed chunks %d-%d: %w", start, end-1, err))
				return
			}
			if len(vecs) != end-start {
				cancel(fmt.Errorf("got %d vectors, want %d", len(vecs), end-start))
				return
			}
			copy(out[start:end], vecs) // write to each slot
		})
	}

	wg.Wait()
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	return out, nil
}
