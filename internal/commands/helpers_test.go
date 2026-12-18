package commands

import (
	"context"
	"testing"
	"time"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/config"
	"github.com/spf13/cobra"
)

func TestCommandContextWithoutTimeoutFlag(t *testing.T) {
	cmd := &cobra.Command{Use: "test"}
	ctx, cancel, err := commandContext(cmd)
	if err != nil {
		t.Fatalf("commandContext: %v", err)
	}
	defer cancel()

	if _, ok := ctx.Deadline(); ok {
		t.Fatal("expected no deadline when timeout flag is absent")
	}
}

func TestCommandContextZeroTimeout(t *testing.T) {
	cmd := &cobra.Command{Use: "test"}
	cmd.Flags().Duration(timeoutFlag, 0, "")
	ctx, cancel, err := commandContext(cmd)
	if err != nil {
		t.Fatalf("commandContext: %v", err)
	}
	defer cancel()

	if _, ok := ctx.Deadline(); ok {
		t.Fatal("expected no deadline when timeout is zero")
	}
}

func TestCommandContextWithTimeout(t *testing.T) {
	cmd := &cobra.Command{Use: "test"}
	cmd.Flags().Duration(timeoutFlag, 30*time.Second, "")
	ctx, cancel, err := commandContext(cmd)
	if err != nil {
		t.Fatalf("commandContext: %v", err)
	}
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

func TestCommandContextFromConfig(t *testing.T) {
	cmd := &cobra.Command{Use: "test"}
	cmd.SetContext(config.WithContext(context.Background(), &config.Config{Timeout: "45s"}))

	ctx, cancel, err := commandContext(cmd)
	if err != nil {
		t.Fatalf("commandContext: %v", err)
	}
	defer cancel()

	deadline, ok := ctx.Deadline()
	if !ok {
		t.Fatal("expected a deadline from config timeout")
	}
	remaining := time.Until(deadline)
	if remaining <= 44*time.Second || remaining > 46*time.Second {
		t.Fatalf("unexpected deadline remaining: %s", remaining)
	}
}

func TestCommandContextFlagOverridesConfigTimeout(t *testing.T) {
	cmd := &cobra.Command{Use: "test"}
	cmd.Flags().Duration(timeoutFlag, 0, "")
	cmd.SetContext(config.WithContext(context.Background(), &config.Config{Timeout: "45s"}))

	if err := cmd.Flags().Set(timeoutFlag, "10s"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel, err := commandContext(cmd)
	if err != nil {
		t.Fatalf("commandContext: %v", err)
	}
	defer cancel()

	deadline, ok := ctx.Deadline()
	if !ok {
		t.Fatal("expected a deadline")
	}
	remaining := time.Until(deadline)
	if remaining > 11*time.Second {
		t.Fatalf("expected flag timeout to override config, got remaining %s", remaining)
	}
}

func TestCommandContextInvalidConfigTimeout(t *testing.T) {
	cmd := &cobra.Command{Use: "test"}
	cmd.SetContext(config.WithContext(context.Background(), &config.Config{Timeout: "nope"}))

	if _, _, err := commandContext(cmd); err == nil {
		t.Fatal("expected error for invalid config timeout")
	}
}

func TestResolveNamespacePrecedence(t *testing.T) {
	newCmd := func() *cobra.Command {
		cmd := &cobra.Command{Use: "test"}
		cmd.Flags().StringP("namespace", "n", "", "")
		return cmd
	}
	cfg := &config.Config{Namespace: "from-config"}

	t.Run("flag beats env and config", func(t *testing.T) {
		t.Setenv("PVC_EXPLORER_NAMESPACE", "from-env")
		cmd := newCmd()
		if err := cmd.Flags().Set("namespace", "from-flag"); err != nil {
			t.Fatal(err)
		}
		cmd.SetContext(config.WithContext(context.Background(), cfg))
		if got := resolveNamespace(cmd); got != "from-flag" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("env beats config", func(t *testing.T) {
		t.Setenv("PVC_EXPLORER_NAMESPACE", "from-env")
		cmd := newCmd()
		cmd.SetContext(config.WithContext(context.Background(), cfg))
		if got := resolveNamespace(cmd); got != "from-env" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("config beats default", func(t *testing.T) {
		t.Setenv("PVC_EXPLORER_NAMESPACE", "")
		cmd := newCmd()
		cmd.SetContext(config.WithContext(context.Background(), cfg))
		if got := resolveNamespace(cmd); got != "from-config" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("default fallback", func(t *testing.T) {
		t.Setenv("PVC_EXPLORER_NAMESPACE", "")
		cmd := newCmd()
		cmd.SetContext(config.WithContext(context.Background(), &config.Config{}))
		if got := resolveNamespace(cmd); got != "default" {
			t.Fatalf("got %q", got)
		}
	})
}

func TestEffectiveTimeoutNegativeFlag(t *testing.T) {
	cmd := &cobra.Command{Use: "test"}
	cmd.Flags().Duration(timeoutFlag, 0, "")
	if err := cmd.Flags().Set(timeoutFlag, "-1s"); err != nil {
		t.Fatal(err)
	}
	if _, err := effectiveTimeout(cmd); err == nil {
		t.Fatal("expected negative timeout error")
	}
}
