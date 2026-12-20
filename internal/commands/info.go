package commands

import (
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func NewInfoCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "info <name>",
		Aliases: []string{"describe"},
		Short:   "Show agent configuration for a PVCExplorer",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := getStructuredOutputFormat(cmd)
			if err != nil {
				return err
			}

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

			ac, err := client.NewAgentClient(ctx, k8s, ns, name)
			if err != nil {
				return err
			}
			defer ac.Close()

			cfg, err := ac.GetConfig(ctx)
			if err != nil {
				return err
			}

			return renderAgentConfig(cmd.OutOrStdout(), cfg, format)
		},
	}
	addOutputFlag(cmd, "Output format: json, yaml")
	return cmd
}

func renderAgentConfig(w io.Writer, cfg *client.AgentConfig, format string) error {
	if cfg == nil {
		cfg = &client.AgentConfig{}
	}
	switch format {
	case outputJSON:
		return writeJSON(w, cfg)
	case outputYAML:
		return writeYAML(w, cfg)
	}

	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintf(tw, "NAMESPACE:\t%s\n", cfg.Namespace)
	_, _ = fmt.Fprintf(tw, "PVC:\t%s\n", cfg.PVC)
	_, _ = fmt.Fprintf(tw, "POD:\t%s\n", cfg.Pod)
	_, _ = fmt.Fprintf(tw, "CLUSTER:\t%s\n", cfg.Cluster)
	_, _ = fmt.Fprintf(tw, "READONLY:\t%v\n", cfg.ReadOnly)
	_, _ = fmt.Fprintf(tw, "FORCE RW:\t%v\n", cfg.ForceRW)
	_, _ = fmt.Fprintf(tw, "PVC WATCH:\t%v\n", cfg.PVCWatch)
	_, _ = fmt.Fprintf(tw, "VERSION:\t%s\n", cfg.Version)
	return tw.Flush()
}
