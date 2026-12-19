package commands

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunInParallelSuccess(t *testing.T) {
	var count atomic.Int32
	err := runInParallel(context.Background(), []string{"a", "b", "c", "d"}, 2, func(string) error {
		time.Sleep(time.Millisecond)
		count.Add(1)
		return nil
	})
	if err != nil {
		t.Fatalf("runInParallel: %v", err)
	}
	if count.Load() != 4 {
		t.Fatalf("expected 4 calls, got %d", count.Load())
	}
}

func TestRunInParallelSequential(t *testing.T) {
	var count atomic.Int32
	err := runInParallel(context.Background(), []string{"a", "b"}, 0, func(string) error {
		count.Add(1)
		return nil
	})
	if err != nil {
		t.Fatalf("runInParallel: %v", err)
	}
	if count.Load() != 2 {
		t.Fatalf("expected 2 calls, got %d", count.Load())
	}
}

func TestRunInParallelReturnsFirstError(t *testing.T) {
	boom := errors.New("boom")
	err := runInParallel(context.Background(), []string{"a", "b", "c"}, 2, func(item string) error {
		if item == "b" {
			return boom
		}
		time.Sleep(5 * time.Millisecond)
		return nil
	})
	if !errors.Is(err, boom) {
		t.Fatalf("expected boom, got %v", err)
	}
}

func TestRunInParallelContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := runInParallel(ctx, []string{"a", "b", "c"}, 2, func(string) error {
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context canceled, got %v", err)
	}
}
