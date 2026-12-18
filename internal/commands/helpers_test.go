package commands

import (
	"testing"
	"time"

	"github.com/spf13/cobra"
)

func TestCommandContextWithoutTimeoutFlag(t *testing.T) {
	cmd := &cobra.Command{Use: "test"}
	ctx, cancel := commandContext(cmd)
	defer cancel()

	if _, ok := ctx.Deadline(); ok {
		t.Fatal("expected no deadline when timeout flag is absent")
	}
}

func TestCommandContextZeroTimeout(t *testing.T) {
	cmd := &cobra.Command{Use: "test"}
	cmd.Flags().Duration(timeoutFlag, 0, "")
	ctx, cancel := commandContext(cmd)
	defer cancel()

	if _, ok := ctx.Deadline(); ok {
		t.Fatal("expected no deadline when timeout is zero")
	}
}

func TestCommandContextWithTimeout(t *testing.T) {
	cmd := &cobra.Command{Use: "test"}
	cmd.Flags().Duration(timeoutFlag, 30*time.Second, "")
	ctx, cancel := commandContext(cmd)
	defer cancel()

	deadline, ok := ctx.Deadline()
	if !ok {
		t.Fatal("expected a deadline when timeout is set")
	}
	remaining := time.Until(deadline)
	if remaining <= 0 || remaining > 31*time.Second {
		t.Fatalf("unexpected deadline remaining: %s", remaining)
	}
}
