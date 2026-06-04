package commands

import (
	"context"
	"os"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func NewCatCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "cat <name> <path>",
		Short: "Display file contents from a PVCExplorer",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)
			name := args[0]
			p := args[1]

			k8s, err := getK8s()
			if err != nil {
				return err
			}

			ac, err := client.NewAgentClient(context.Background(), k8s, ns, name)
			if err != nil {
				return err
			}
			defer ac.Close()

			data, err := ac.CatFile(context.Background(), p)
			if err != nil {
				return err
			}
			os.Stdout.Write(data)
			return nil
		},
	}
}
