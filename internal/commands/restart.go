package commands

import (
	"fmt"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func NewRestartCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "restart <name>",
		Short: "Restart the agent pod for a PVCExplorer",
		Long: `Restart the agent pod for a PVCExplorer.

The running agent pod is deleted and the controller recreates it. The explorer
must be awake (Running); use 'wake' first if it is scaled to zero.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)
			name := args[0]

			ctx, cancel, err := commandContext(cmd)
			if err != nil {
				return err
			}
			defer cancel()

			k8s, err := getK8s()
			if err != nil {
				return err
			}

			podName, err := k8s.RestartAgent(ctx, ns, name)
			if err != nil {
				return fmt.Errorf("restart: %w", err)
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Restarted %s/%s (deleted pod %s)\n", ns, name, podName)
			return nil
		},
	}
}
