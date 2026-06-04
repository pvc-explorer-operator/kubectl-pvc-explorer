package commands

import (
	"context"
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func NewLsCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "ls <name> [path]",
		Short: "List files in a PVCExplorer",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)
			name := args[0]
			p := "/"
			if len(args) > 1 {
				p = args[1]
			}

			k8s, err := getK8s()
			if err != nil {
				return err
			}

			ac, err := client.NewAgentClient(context.Background(), k8s, ns, name)
			if err != nil {
				return err
			}
			defer ac.Close()

			resp, err := ac.ListFiles(context.Background(), p)
			if err != nil {
				return err
			}

			w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
			fmt.Fprintln(w, "NAME\tSIZE\tTYPE\tMODIFIED")
			for _, e := range resp.Entries {
				typ := "file"
				if e.IsDir {
					typ = "dir"
				}
				size := fmt.Sprintf("%d", e.Size)
				if e.IsDir {
					size = "-"
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", e.Name, size, typ, e.ModTime)
			}
			w.Flush()
			return nil
		},
	}
}
