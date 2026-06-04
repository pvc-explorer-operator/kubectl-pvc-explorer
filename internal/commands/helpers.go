package commands

import (
	"os"

	"github.com/spf13/cobra"
)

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
