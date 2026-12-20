package commands

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func NewDeleteCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <name>",
		Short: "Delete a PVCExplorer resource",
		Long: `Delete a PVCExplorer custom resource.

The controller garbage-collects the explorer's dependent resources (agent
deployment, pods, service, and token secret). Deletion is confirmed
interactively; pass --yes to skip the prompt.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)
			name := args[0]

			yes, _ := cmd.Flags().GetBool("yes")
			if !yes {
				ok, err := confirmDeletion(cmd.InOrStdin(), cmd.ErrOrStderr(), ns, name)
				if err != nil {
					return fmt.Errorf("confirm deletion: %w", err)
				}
				if !ok {
					_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Deletion of PVCExplorer %s/%s aborted\n", ns, name)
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

			if err := k8s.DeleteExplorer(ctx, ns, name); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "PVCExplorer %s/%s deleted\n", ns, name)
			return nil
		},
	}

	cmd.Flags().BoolP("yes", "y", false, "Skip confirmation prompt")
	return cmd
}

func confirmDeletion(in io.Reader, out io.Writer, ns, name string) (bool, error) {
	return confirmAction(in, out, fmt.Sprintf("Delete PVCExplorer %s/%s? (y/N): ", ns, name))
}

func confirmAction(in io.Reader, out io.Writer, prompt string) (bool, error) {
	_, _ = fmt.Fprint(out, prompt)
	scanner := bufio.NewScanner(in)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return false, err
		}
		return false, nil
	}
	answer := strings.ToLower(strings.TrimSpace(scanner.Text()))
	return answer == "y" || answer == "yes", nil
}
