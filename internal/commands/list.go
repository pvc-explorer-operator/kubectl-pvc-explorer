package commands

import (
	"context"
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func NewListCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List all PVCExplorers",
		RunE: func(cmd *cobra.Command, args []string) error {
			ns, _ := cmd.Flags().GetString("namespace")

			k8s, err := getK8s()
			if err != nil {
				return err
			}

			explorers, err := k8s.ListExplorers(context.Background(), ns)
			if err != nil {
				return err
			}

			w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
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
}
