package commands

import (
	"fmt"
	"sort"
	"text/tabwriter"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func NewScopeCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "scope",
		Short: "Inspect PVCExplorerScopes",
		Long:  "Inspect cluster-scoped PVCExplorerScope resources that group explorers and provide defaults.",
	}
	cmd.AddCommand(newScopeListCmd(getK8s))
	return cmd
}

func newScopeListCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List PVCExplorerScopes",
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := getOutputFormat(cmd)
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

			scopes, err := k8s.ListScopes(ctx)
			if err != nil {
				return err
			}

			summaries := make([]client.ScopeSummary, 0, len(scopes))
			for _, s := range scopes {
				summaries = append(summaries, client.ToScopeSummary(s))
			}
			sort.SliceStable(summaries, func(i, j int) bool {
				return summaries[i].Name < summaries[j].Name
			})
			return renderScopeList(cmd.OutOrStdout(), summaries, format)
		},
	}
	addOutputFlag(cmd, "Output format: wide, json, yaml")
	return cmd
}

func renderScopeList(w interface{ Write([]byte) (int, error) }, summaries []client.ScopeSummary, format string) error {
	switch format {
	case outputJSON:
		return writeJSON(w, summaries)
	case outputYAML:
		return writeYAML(w, summaries)
	}

	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	if format == outputWide {
		fmt.Fprintln(tw, "NAME\tNAMESPACES\tEXPLORERS\tDELETION POLICY\tDISCOVERY")
		for _, s := range summaries {
			fmt.Fprintf(tw, "%s\t%d\t%d\t%s\t%s\n",
				s.Name, s.NamespaceCount, s.ExplorerCount, s.DeletionPolicy, s.DiscoveryMode)
		}
	} else {
		fmt.Fprintln(tw, "NAME\tNAMESPACES\tEXPLORERS")
		for _, s := range summaries {
			fmt.Fprintf(tw, "%s\t%d\t%d\n", s.Name, s.NamespaceCount, s.ExplorerCount)
		}
	}
	return tw.Flush()
}
