package commands

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/config"
	"github.com/spf13/cobra"
)

const timeoutFlag = "timeout"

func resolveNamespace(cmd *cobra.Command) string {
	ns, _ := cmd.Flags().GetString("namespace")
	if ns != "" {
		return ns
	}
	if v := os.Getenv("PVC_EXPLORER_NAMESPACE"); v != "" {
		return v
	}
	if v := config.FromContext(cmd.Context()).Namespace; v != "" {
		return v
	}
	return "default"
}

func effectiveTimeout(cmd *cobra.Command) (time.Duration, error) {
	timeout, err := cmd.Flags().GetDuration(timeoutFlag)
	flagAvailable := err == nil
	if flagAvailable && (cmd.Flags().Changed(timeoutFlag) || timeout > 0) {
		if timeout < 0 {
			return 0, fmt.Errorf("--timeout must be non-negative, got %s", timeout)
		}
		return timeout, nil
	}
	return config.FromContext(cmd.Context()).ParseTimeout()
}

// commandContext returns a context bounded by the effective timeout
// (flag > config > none). A timeout of zero means no deadline.
func commandContext(cmd *cobra.Command) (context.Context, context.CancelFunc, error) {
	timeout, err := effectiveTimeout(cmd)
	if err != nil {
		return nil, nil, err
	}
	if timeout <= 0 {
		return context.Background(), func() {}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	return ctx, cancel, nil
}
