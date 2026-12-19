package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/signal"
	"syscall"
	"time"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func NewWatchCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "watch <name> <path>",
		Aliases: []string{"follow"},
		Short:   "Watch a file in a PVCExplorer for new content",
		Long: `Watch a file in a PVCExplorer's mounted PVC and print new content as it grows.

The last --lines lines of the existing file are printed first, then the file is
polled at --interval and any appended data is written to stdout. Press Ctrl+C to
stop watching.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)
			name := args[0]
			p := args[1]

			lines, _ := cmd.Flags().GetInt("lines")
			if lines < 0 {
				return fmt.Errorf("--lines must be non-negative, got %d", lines)
			}
			interval, _ := cmd.Flags().GetDuration("interval")
			if interval <= 0 {
				return fmt.Errorf("--interval must be positive, got %s", interval)
			}

			baseCtx, cancel, err := commandContext(cmd)
			if err != nil {
				return err
			}
			defer cancel()

			ctx, stop := signal.NotifyContext(baseCtx, syscall.SIGINT, syscall.SIGTERM)
			defer stop()

			k8s, err := getK8s()
			if err != nil {
				return err
			}

			ac, err := client.NewAgentClient(ctx, k8s, ns, name)
			if err != nil {
				return err
			}
			defer ac.Close()

			fetch := func(ctx context.Context) ([]byte, error) {
				data, _, err := ac.DownloadFile(ctx, p)
				return data, err
			}
			return watchFile(ctx, cmd.OutOrStdout(), fetch, lines, interval)
		},
	}

	cmd.Flags().IntP("lines", "n", 10, "Number of existing lines to print before following")
	cmd.Flags().Duration("interval", time.Second, "Polling interval for file changes")
	return cmd
}

func watchFile(ctx context.Context, out io.Writer, fetch func(context.Context) ([]byte, error), initialLines int, interval time.Duration) error {
	data, err := fetch(ctx)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}
	if _, err := out.Write(tailLines(data, initialLines)); err != nil {
		return err
	}
	offset := len(data)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.Canceled) {
				return nil
			}
			return ctx.Err()
		case <-ticker.C:
		}

		data, err := fetch(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		}
		if len(data) < offset {
			// File was truncated or replaced; print the new contents.
			offset = 0
		}
		if len(data) > offset {
			if _, err := out.Write(data[offset:]); err != nil {
				return err
			}
			offset = len(data)
		}
	}
}
