package commands

import (
	"fmt"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func NewRmCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rm <name> <path>",
		Short: "Delete a file or directory from a PVCExplorer",
		Long: `Delete a file or directory from a PVCExplorer's mounted PVC.

Directories are deleted recursively. Deletion is confirmed interactively;
pass --yes to skip the prompt.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)
			name := args[0]
			p := args[1]

			yes, _ := cmd.Flags().GetBool("yes")
			if !yes {
				ok, err := confirmAction(cmd.InOrStdin(), cmd.ErrOrStderr(),
					fmt.Sprintf("Delete %q from PVCExplorer %s/%s? (y/N): ", p, ns, name))
				if err != nil {
					return fmt.Errorf("confirm deletion: %w", err)
				}
				if !ok {
					_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Deletion of %q from PVCExplorer %s/%s aborted\n", p, ns, name)
					return nil
				}
			}

			ctx, cancel, err := commandContext(cmd)
			if err != nil {
				return err
			}
			defer cancel()

			k8s, err := getK8s()
			if err != nil {
				return err
			}

			ac, err := client.NewAgentClient(ctx, k8s, ns, name)
			if err != nil {
				return err
			}
			defer ac.Close()

			if err := ac.RemovePath(ctx, p); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Deleted %q from PVCExplorer %s/%s\n", p, ns, name)
			return nil
		},
	}

	cmd.Flags().BoolP("yes", "y", false, "Skip confirmation prompt")
	return cmd
}
