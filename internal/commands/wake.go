package commands

import (
	"context"
	"errors"
	"fmt"
	"os/signal"
	"syscall"
	"time"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func NewWakeCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "wake <name>",
		Short: "Wake a PVCExplorer agent (scale from 0 to 1)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)
			name := args[0]

			k8s, err := getK8s()
			if err != nil {
				return err
			}

			baseCtx, cancel, err := commandContext(cmd)
			if err != nil {
				return err
			}
			defer cancel()

			ctx, stop := signal.NotifyContext(
				baseCtx,
				syscall.SIGINT,
				syscall.SIGTERM,
			)
			defer stop()

			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Waking %s/%s... ", ns, name)
			if err := k8s.WakeExplorer(ctx, ns, name); err != nil {
				if errors.Is(err, context.Canceled) {
					_, _ = fmt.Fprintln(cmd.OutOrStdout(), "\nInterrupted")
					return nil
				}
				return fmt.Errorf("wake: %w", err)
			}
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "waking signal sent")
			wait, _ := cmd.Flags().GetDuration("wait")
			if wait > 0 {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Waiting up to %s for Running phase... ", wait)
				if err := k8s.WaitRunning(ctx, ns, name, wait); err != nil {
					if errors.Is(err, context.Canceled) {
						_, _ = fmt.Fprintln(cmd.OutOrStdout(), "\nInterrupted")
						return nil
					}
					return err
				}
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), "ready!")
			}
			return nil
		},
	}
	cmd.Flags().Duration("wait", 60*time.Second, "Wait up to duration for agent to be ready (0 = no wait)")
	return cmd
}
