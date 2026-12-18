package commands

import (
	"fmt"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func NewLogsCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "logs <name>",
		Short: "Show logs from the agent pod",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)
			name := args[0]

			opts, err := logsOptionsFromFlags(cmd)
			if err != nil {
				return err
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

			return k8s.StreamAgentLogs(ctx, ns, name, opts, cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolP("follow", "f", false, "Follow log output")
	cmd.Flags().Bool("timestamps", false, "Include timestamps on each log line")
	cmd.Flags().Int64("tail", -1, "Number of lines to show from the end of the logs (-1 = all)")
	return cmd
}

func logsOptionsFromFlags(cmd *cobra.Command) (client.AgentLogsOptions, error) {
	var opts client.AgentLogsOptions
	opts.Follow, _ = cmd.Flags().GetBool("follow")
	opts.Timestamps, _ = cmd.Flags().GetBool("timestamps")

	tail, _ := cmd.Flags().GetInt64("tail")
	if tail < -1 {
		return opts, fmt.Errorf("--tail must be >= -1, got %d", tail)
	}
	if tail >= 0 {
		opts.TailLines = &tail
	}
	return opts, nil
}
