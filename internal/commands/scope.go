package commands

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	pvcv1 "github.com/pvc-explorer-operator/pvc-explorer/api/v1alpha1"
	"github.com/spf13/cobra"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func NewScopeCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "scope",
		Short: "Inspect PVCExplorerScopes",
		Long:  "Inspect cluster-scoped PVCExplorerScope resources that group explorers and provide defaults.",
	}
	cmd.AddCommand(newScopeListCmd(getK8s))
	cmd.AddCommand(newScopeInfoCmd(getK8s))
	cmd.AddCommand(newScopeLsCmd(getK8s))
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

func newScopeInfoCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "info <name>",
		Short: "Show PVCExplorerScope details",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := getStructuredOutputFormat(cmd)
			if err != nil {
				return err
			}
			showExplorers, _ := cmd.Flags().GetBool("explorers")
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

			scope, err := k8s.GetScope(ctx, name)
			if err != nil {
				return err
			}

			var summaries []client.ExplorerSummary
			if showExplorers {
				explorers, err := k8s.ListScopeExplorers(ctx, name)
				if err != nil {
					return err
				}
				summaries = make([]client.ExplorerSummary, 0, len(explorers))
				for _, e := range explorers {
					summaries = append(summaries, client.ToSummary(e))
				}
			}

			return renderScopeInfo(cmd.OutOrStdout(), scope, summaries, showExplorers, format)
		},
	}
	addOutputFlag(cmd, "Output format: json, yaml")
	cmd.Flags().Bool("explorers", false, "Include explorers owned by the scope")
	return cmd
}

func newScopeLsCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ls <name>",
		Short: "List explorers owned by a PVCExplorerScope",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := getOutputFormat(cmd)
			if err != nil {
				return err
			}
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

			explorers, err := k8s.ListScopeExplorers(ctx, name)
			if err != nil {
				return err
			}
			summaries := make([]client.ExplorerSummary, 0, len(explorers))
			for _, e := range explorers {
				summaries = append(summaries, client.ToSummary(e))
			}
			return renderScopeExplorers(cmd.OutOrStdout(), summaries, format)
		},
	}
	addOutputFlag(cmd, "Output format: wide, json, yaml")
	return cmd
}

type scopeInfoWithExplorers struct {
	Scope     *pvcv1.PVCExplorerScope  `json:"scope"`
	Explorers []client.ExplorerSummary `json:"explorers"`
}

func renderScopeInfo(w io.Writer, scope *pvcv1.PVCExplorerScope, explorers []client.ExplorerSummary, showExplorers bool, format string) error {
	if scope == nil {
		scope = &pvcv1.PVCExplorerScope{}
	}
	if format == outputJSON || format == outputYAML {
		var payload any = scope
		if showExplorers {
			if explorers == nil {
				explorers = []client.ExplorerSummary{}
			}
			payload = scopeInfoWithExplorers{Scope: scope, Explorers: explorers}
		}
		if format == outputJSON {
			return writeJSON(w, payload)
		}
		return writeYAML(w, payload)
	}

	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintf(tw, "NAME:\t%s\n", scope.Name)
	if scope.Spec.DeletionPolicy != "" {
		_, _ = fmt.Fprintf(tw, "DELETION POLICY:\t%s\n", scope.Spec.DeletionPolicy)
	}
	_, _ = fmt.Fprintln(tw, "SPEC:")
	_, _ = fmt.Fprintln(tw, "  Namespaces:")
	_, _ = fmt.Fprintf(tw, "    Names:\t%s\n", joinOrDash(scope.Spec.Namespaces.Names))
	_, _ = fmt.Fprintf(tw, "    LabelSelector:\t%s\n", formatLabelSelector(scope.Spec.Namespaces.LabelSelector))
	_, _ = fmt.Fprintln(tw, "  Discovery:")
	_, _ = fmt.Fprintf(tw, "    Mode:\t%s\n", scope.Spec.Discovery.Mode)
	_, _ = fmt.Fprintf(tw, "    PVCNames:\t%s\n", joinOrDash(scope.Spec.Discovery.PVCNames))
	_, _ = fmt.Fprintf(tw, "    ExcludePVCs:\t%s\n", joinOrDash(scope.Spec.Discovery.ExcludePVCs))
	_, _ = fmt.Fprintln(tw, "  Defaults:")
	_, _ = fmt.Fprintf(tw, "    Mode:\t%s\n", scope.Spec.Defaults.Mode)
	_, _ = fmt.Fprintf(tw, "    Image:\t%s\n", dashIfEmpty(scope.Spec.Defaults.Image))
	_, _ = fmt.Fprintf(tw, "    ForceRW:\t%v\n", scope.Spec.Defaults.ForceRW)
	_, _ = fmt.Fprintf(tw, "    IdleTimeout:\t%s\n", dashIfEmpty(scope.Spec.Defaults.Scaling.IdleTimeout))
	_, _ = fmt.Fprintf(tw, "    StartupTimeout:\t%s\n", dashIfEmpty(scope.Spec.Defaults.Scaling.StartupTimeout))
	_, _ = fmt.Fprintf(tw, "    AllowNodeAffinity:\t%v\n", scope.Spec.Defaults.MountStrategy.AllowNodeAffinity)
	_, _ = fmt.Fprintf(tw, "    FallbackOnConflict:\t%s\n", scope.Spec.Defaults.MountStrategy.FallbackOnConflict)
	_, _ = fmt.Fprintln(tw, "STATUS:")
	_, _ = fmt.Fprintf(tw, "  NamespaceCount:\t%d\n", scope.Status.NamespaceCount)
	_, _ = fmt.Fprintf(tw, "  ExplorerCount:\t%d\n", scope.Status.ExplorerCount)
	_, _ = fmt.Fprintf(tw, "  ObservedGeneration:\t%d\n", scope.Status.ObservedGeneration)
	if err := tw.Flush(); err != nil {
		return err
	}
	if showExplorers {
		if _, err := fmt.Fprintln(w, "EXPLORERS:"); err != nil {
			return err
		}
		return renderScopeExplorers(w, explorers, outputDefault)
	}
	return nil
}

func renderScopeExplorers(w io.Writer, summaries []client.ExplorerSummary, format string) error {
	switch format {
	case outputJSON:
		return writeJSON(w, summaries)
	case outputYAML:
		return writeYAML(w, summaries)
	}
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	if format == outputWide {
		_, _ = fmt.Fprintln(tw, "NAME\tNAMESPACE\tPVC\tMODE\tPHASE\tREADONLY\tAGENT ENDPOINT")
		for _, s := range summaries {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%v\t%s\n",
				s.Name, s.Namespace, s.PVCName, s.Mode, s.Phase, s.ReadOnly, s.AgentEndpoint)
		}
		return tw.Flush()
	}
	_, _ = fmt.Fprintln(tw, "NAME\tNAMESPACE\tPVC\tPHASE\tREADONLY")
	for _, s := range summaries {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%v\n", s.Name, s.Namespace, s.PVCName, s.Phase, s.ReadOnly)
	}
	return tw.Flush()
}

func joinOrDash(values []string) string {
	if len(values) == 0 {
		return "-"
	}
	return strings.Join(values, ", ")
}

func dashIfEmpty(v string) string {
	if v == "" {
		return "-"
	}
	return v
}

func formatLabelSelector(sel *metav1.LabelSelector) string {
	if sel == nil || (len(sel.MatchLabels) == 0 && len(sel.MatchExpressions) == 0) {
		return "-"
	}
	var parts []string
	keys := make([]string, 0, len(sel.MatchLabels))
	for k := range sel.MatchLabels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts = append(parts, k+"="+sel.MatchLabels[k])
	}
	for _, expr := range sel.MatchExpressions {
		parts = append(parts, fmt.Sprintf("%s %s (%s)", expr.Key, expr.Operator, strings.Join(expr.Values, ",")))
	}
	return strings.Join(parts, ", ")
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
		_, _ = fmt.Fprintln(tw, "NAME\tNAMESPACES\tEXPLORERS\tDELETION POLICY\tDISCOVERY")
		for _, s := range summaries {
			_, _ = fmt.Fprintf(tw, "%s\t%d\t%d\t%s\t%s\n",
				s.Name, s.NamespaceCount, s.ExplorerCount, s.DeletionPolicy, s.DiscoveryMode)
		}
	} else {
		_, _ = fmt.Fprintln(tw, "NAME\tNAMESPACES\tEXPLORERS")
		for _, s := range summaries {
			_, _ = fmt.Fprintf(tw, "%s\t%d\t%d\n", s.Name, s.NamespaceCount, s.ExplorerCount)
		}
	}
	return tw.Flush()
}
