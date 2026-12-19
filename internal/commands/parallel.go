package commands

import (
	"context"
	"io"
	"sync"
)

// lockedWriter serializes writes from concurrent cp transfers.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func newLockedWriter(w io.Writer) io.Writer {
	if w == nil {
		return io.Discard
	}
	return &lockedWriter{w: w}
}

// runInParallel runs fn for each item with at most concurrency workers. It
// stops scheduling new items after the first error and returns that error.
func runInParallel(ctx context.Context, items []string, concurrency int, fn func(string) error) error {
	if concurrency < 1 {
		concurrency = 1
	}
	if concurrency == 1 || len(items) <= 1 {
		for _, item := range items {
			if err := fn(item); err != nil {
				return err
			}
		}
		return nil
	}

	parentCtx := ctx
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	canceled := false

	jobs := make(chan string)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error

	workers := concurrency
	if workers > len(items) {
		workers = len(items)
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := range jobs {
				if err := fn(item); err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
						cancel()
					}
					mu.Unlock()
					return
				}
			}
		}()
	}

sendLoop:
	for _, item := range items {
		select {
		case jobs <- item:
		case <-ctx.Done():
			canceled = true
			break sendLoop
		}
	}
	close(jobs)
	wg.Wait()

	mu.Lock()
	err := firstErr
	mu.Unlock()
	if err != nil {
		return err
	}
	if canceled && parentCtx.Err() != nil {
		return parentCtx.Err()
	}
	return nil
}
