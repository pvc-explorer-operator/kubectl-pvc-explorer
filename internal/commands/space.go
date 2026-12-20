package commands

import (
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func NewSpaceCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "space <name>",
		Aliases: []string{"df"},
		Short:   "Show disk usage for a PVCExplorer",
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

			info, err := ac.GetSpace(ctx)
			if err != nil {
				return err
			}
			return renderSpace(cmd.OutOrStdout(), info, format)
		},
	}

	addOutputFlag(cmd, "Output format: json, yaml")
	return cmd
}

func renderSpace(w io.Writer, info *client.SpaceInfo, format string) error {
	switch format {
	case outputJSON:
		return writeJSON(w, info)
	case outputYAML:
		return writeYAML(w, info)
	}

	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	_, _ = fmt.Fprintln(tw, "USED\tTOTAL\tFREE")
	_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n",
		humanBytes(info.Used), humanBytes(info.Total), humanBytes(info.Free))
	return tw.Flush()
}

func humanBytes(n uint64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	value := float64(n)
	i := 0
	for value >= unit && i < len(units) {
		value /= unit
		i++
	}
	return fmt.Sprintf("%.1f %s", value, units[i-1])
}
