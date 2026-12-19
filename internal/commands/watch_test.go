package commands

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	pvclient "github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
)

func TestWatchFilePrintsInitialAndNewContent(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	seq := []string{
		"one\ntwo\n",
		"one\ntwo\nthree\n",
		"one\ntwo\nthree\n",
		"one\ntwo\nthree\nfour\n",
	}
	calls := 0
	fetch := func(context.Context) ([]byte, error) {
		calls++
		idx := calls - 1
		if idx >= len(seq) {
			idx = len(seq) - 1
		}
		if calls >= len(seq) {
			cancel()
		}
		return []byte(seq[idx]), nil
	}

	var out bytes.Buffer
	if err := watchFile(ctx, &out, fetch, 1, time.Millisecond); err != nil {
		t.Fatalf("watchFile: %v", err)
	}
	if got, want := out.String(), "two\nthree\nfour\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestWatchFileTruncation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	seq := []string{"aaaa\nbbbb\n", "cccc\n"}
	calls := 0
	fetch := func(context.Context) ([]byte, error) {
		calls++
		idx := calls - 1
		if idx >= len(seq) {
			idx = len(seq) - 1
		}
		if calls >= len(seq) {
			cancel()
		}
		return []byte(seq[idx]), nil
	}

	var out bytes.Buffer
	if err := watchFile(ctx, &out, fetch, 10, time.Millisecond); err != nil {
		t.Fatalf("watchFile: %v", err)
	}
	if got, want := out.String(), "aaaa\nbbbb\ncccc\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestWatchFileZeroInitialLines(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	seq := []string{"old\n", "old\nnew\n"}
	calls := 0
	fetch := func(context.Context) ([]byte, error) {
		calls++
		idx := calls - 1
		if idx >= len(seq) {
			idx = len(seq) - 1
		}
		if calls >= len(seq) {
			cancel()
		}
		return []byte(seq[idx]), nil
	}

	var out bytes.Buffer
	if err := watchFile(ctx, &out, fetch, 0, time.Millisecond); err != nil {
		t.Fatalf("watchFile: %v", err)
	}
	if got, want := out.String(), "new\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestWatchFileInitialFetchError(t *testing.T) {
	err := watchFile(context.Background(), &bytes.Buffer{}, func(context.Context) ([]byte, error) {
		return nil, errors.New("boom")
	}, 10, time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("expected initial fetch error, got %v", err)
	}
}

func TestWatchFilePollFetchError(t *testing.T) {
	calls := 0
	err := watchFile(context.Background(), &bytes.Buffer{}, func(context.Context) ([]byte, error) {
		calls++
		if calls == 1 {
			return []byte("a\n"), nil
		}
		return nil, errors.New("poll boom")
	}, 10, time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "poll boom") {
		t.Fatalf("expected poll fetch error, got %v", err)
	}
}

func TestWatchFileTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	err := watchFile(ctx, &bytes.Buffer{}, func(context.Context) ([]byte, error) {
		return []byte("a\n"), nil
	}, 10, time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
}

func TestWatchRequiresArgs(t *testing.T) {
	for _, args := range [][]string{{}, {"demo"}} {
		cmd := NewWatchCmd(func() (*pvclient.K8sClient, error) {
			t.Fatal("getK8s should not be called with missing arguments")
			return nil, nil
		})
		cmd.SilenceErrors = true
		cmd.SilenceUsage = true
		cmd.SetArgs(args)

		if err := cmd.Execute(); err == nil {
			t.Fatalf("expected error for args %v", args)
		}
	}
}

func TestWatchRejectsExtraArgs(t *testing.T) {
	cmd := NewWatchCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called with extra args")
		return nil, nil
	})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetArgs([]string{"demo", "/data/file", "extra"})

	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error for extra arguments")
	}
}

func TestWatchRejectsInvalidFlags(t *testing.T) {
	cases := [][]string{
		{"demo", "/data/file", "--lines=-1"},
		{"demo", "/data/file", "--interval=0"},
		{"demo", "/data/file", "--interval=-1s"},
	}
	for _, args := range cases {
		cmd := NewWatchCmd(func() (*pvclient.K8sClient, error) {
			t.Fatal("getK8s should not be called with invalid flags")
			return nil, nil
		})
		cmd.SilenceErrors = true
		cmd.SilenceUsage = true
		cmd.SetArgs(args)

		if err := cmd.Execute(); err == nil {
			t.Fatalf("expected error for args %v", args)
		}
	}
}

func TestWatchHasFollowAlias(t *testing.T) {
	cmd := NewWatchCmd(func() (*pvclient.K8sClient, error) { return nil, nil })
	if !cmd.HasAlias("follow") {
		t.Fatal("expected watch command to have follow alias")
	}
}

func TestWatchPropagatesK8sError(t *testing.T) {
	cmd := NewWatchCmd(func() (*pvclient.K8sClient, error) {
		return nil, errors.New("k8s boom")
	})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetArgs([]string{"demo", "/data/file"})

	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "k8s boom") {
		t.Fatalf("expected k8s error, got %v", err)
	}
}
