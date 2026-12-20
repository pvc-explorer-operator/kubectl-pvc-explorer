package commands

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
	corev1 "k8s.io/api/core/v1"
)

func NewEventsCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "events <name>",
		Short: "Show Kubernetes events for a PVCExplorer and its agent pod",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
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

			events, err := k8s.ListExplorerEvents(ctx, ns, name)
			if err != nil {
				return fmt.Errorf("events: %w", err)
			}
			if len(events) == 0 {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "No events found for %s/%s\n", ns, name)
				return nil
			}
			return renderEvents(cmd.OutOrStdout(), events)
		},
	}
}

func renderEvents(w io.Writer, events []corev1.Event) error {
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	_, _ = fmt.Fprintln(tw, "LAST SEEN\tTYPE\tREASON\tOBJECT\tMESSAGE")
	for _, event := range events {
		object := strings.ToLower(event.InvolvedObject.Kind) + "/" + event.InvolvedObject.Name
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
			formatEventAge(event), event.Type, event.Reason, object, event.Message)
	}
	return tw.Flush()
}

func formatEventAge(event corev1.Event) string {
	ts := client.EventTimestamp(event)
	if ts.IsZero() {
		return "-"
	}
	age := max(time.Since(ts), 0)
	switch {
	case age < time.Minute:
		return fmt.Sprintf("%ds", int(age.Seconds()))
	case age < time.Hour:
		return fmt.Sprintf("%dm", int(age.Minutes()))
	case age < 24*time.Hour:
		return fmt.Sprintf("%dh", int(age.Hours()))
	default:
		return fmt.Sprintf("%dd", int(age.Hours()/24))
	}
}
