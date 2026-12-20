package commands

import (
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
			format, err := getOutputFormat(cmd)
			if err != nil {
				return err
			}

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

			ctx, cancel, err := commandContext(cmd)
			if err != nil {
				return err
			}
			defer cancel()

			k8s, err := getK8s()
			if err != nil {
				return err
			}

			explorers, err := k8s.ListExplorers(ctx, ns)
			if err != nil {
				return err
			}

			summaries := make([]client.ExplorerSummary, 0, len(explorers))
			for _, e := range explorers {
				summaries = append(summaries, client.ToSummary(e))
			}

			switch format {
			case outputJSON:
				return writeJSON(cmd.OutOrStdout(), summaries)
			case outputYAML:
				return writeYAML(cmd.OutOrStdout(), summaries)
			}

			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 3, ' ', 0)
			if format == outputWide {
				_, _ = fmt.Fprintln(w, "NAME\tNAMESPACE\tPVC\tMODE\tPHASE\tREADONLY\tAGENT ENDPOINT")
				for _, s := range summaries {
					_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%v\t%s\n",
						s.Name, s.Namespace, s.PVCName, s.Mode, s.Phase, s.ReadOnly, s.AgentEndpoint)
				}
			} else {
				_, _ = fmt.Fprintln(w, "NAME\tNAMESPACE\tPVC\tPHASE\tREADONLY")
				for _, s := range summaries {
					_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%v\n",
						s.Name, s.Namespace, s.PVCName, s.Phase, s.ReadOnly)
				}
			}
			return w.Flush()
		},
	}
	cmd.Flags().BoolP("all-namespaces", "A", false, "List PVCExplorers across all namespaces")
	addOutputFlag(cmd, "Output format: wide, json, yaml")
	return cmd
}
