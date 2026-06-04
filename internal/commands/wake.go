package commands

import (
	"context"
	"fmt"
	"time"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func NewWakeCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "wake <name>",
		Short: "Wake a PVCExplorer agent (scale from 0 to 1)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)
			name := args[0]

			k8s, err := getK8s()
			if err != nil {
				return err
			}

			fmt.Printf("Waking %s/%s... ", ns, name)
			if err := k8s.WakeExplorer(context.Background(), ns, name); err != nil {
				return fmt.Errorf("wake: %w", err)
			}
			fmt.Println("waking signal sent")

			wait, _ := cmd.Flags().GetDuration("wait")
			if wait > 0 {
				fmt.Printf("Waiting up to %s for Running phase... ", wait)
				if err := k8s.WaitRunning(context.Background(), ns, name, wait); err != nil {
					return err
				}
				fmt.Println("ready!")
			}
			return nil
		},
	}
	cmd.Flags().Duration("wait", 60*time.Second, "Wait up to duration for agent to be ready (0 = no wait)")
	return cmd
}
