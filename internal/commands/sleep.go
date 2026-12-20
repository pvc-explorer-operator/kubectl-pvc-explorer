package commands

import (
	"fmt"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func NewSleepCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "sleep <name>",
		Short: "Sleep a PVCExplorer agent (scale to 0)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)
			name := args[0]

			k8s, err := getK8s()
			if err != nil {
				return err
			}

			ctx, cancel, err := commandContext(cmd)
			if err != nil {
				return err
			}
			defer cancel()

			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Sleeping %s/%s... ", ns, name)
			if err := k8s.SleepExplorer(ctx, ns, name); err != nil {
				return fmt.Errorf("sleep: %w", err)
			}
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "done")
			return nil
		},
	}
}
