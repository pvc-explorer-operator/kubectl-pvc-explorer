package commands

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

type catReader interface {
	CatFile(ctx context.Context, p string) ([]byte, error)
}

func NewCatCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "cat <name> <path> [path...]",
		Short: "Display file contents from a PVCExplorer",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)
			name := args[0]
			paths := args[1:]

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

			return catFiles(ctx, ac, paths, cmd.OutOrStdout())
		},
	}
}

func catFiles(ctx context.Context, ac catReader, paths []string, out io.Writer) error {
	var errs []error
	for _, p := range paths {
		data, err := ac.CatFile(ctx, p)
		if err != nil {
			errs = append(errs, fmt.Errorf("cat %s: %w", p, err))
			continue
		}
		if _, err := out.Write(data); err != nil {
			return err
		}
	}
	return errors.Join(errs...)
}
