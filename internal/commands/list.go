package commands

import (
	"context"
	"fmt"
	"text/tabwriter"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func NewListCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List PVCExplorers",
		RunE: func(cmd *cobra.Command, args []string) error {
			allNamespaces, _ := cmd.Flags().GetBool("all-namespaces")
			ns, _ := cmd.Flags().GetString("namespace")
			if allNamespaces && (cmd.Flags().Changed("namespace") || ns != "") {
				return fmt.Errorf("--all-namespaces and --namespace are mutually exclusive")
			}
			if allNamespaces {
				ns = ""
			} else {
				ns = resolveNamespace(cmd)
			}

			k8s, err := getK8s()
			if err != nil {
				return err
			}

			explorers, err := k8s.ListExplorers(context.Background(), ns)
			if err != nil {
				return err
			}

			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 3, ' ', 0)
			fmt.Fprintln(w, "NAME\tNAMESPACE\tPVC\tPHASE\tREADONLY")
			for _, e := range explorers {
				s := client.ToSummary(e)
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%v\n",
					s.Name, s.Namespace, s.PVCName, s.Phase, s.ReadOnly)
			}
			w.Flush()
			return nil
		},
	}
	cmd.Flags().BoolP("all-namespaces", "A", false, "List PVCExplorers across all namespaces")
	return cmd
}
