package commands

import (
	"context"
	"os"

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
	return "default"
}

// commandContext returns a context bounded by the root --timeout flag.
// A timeout of zero (the default) means no deadline.
func commandContext(cmd *cobra.Command) (context.Context, context.CancelFunc) {
	timeout, err := cmd.Flags().GetDuration(timeoutFlag)
	if err != nil || timeout <= 0 {
		return context.Background(), func() {}
	}
	return context.WithTimeout(context.Background(), timeout)
}
