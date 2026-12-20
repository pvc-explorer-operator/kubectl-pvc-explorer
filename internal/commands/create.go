package commands

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	pvcv1 "github.com/pvc-explorer-operator/pvc-explorer/api/v1alpha1"
	"github.com/spf13/cobra"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	sigsyaml "sigs.k8s.io/yaml"
)

func NewCreateCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a PVCExplorer resource",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)
			name := args[0]

			pvcName, _ := cmd.Flags().GetString("pvc")
			if pvcName == "" {
				return fmt.Errorf("--pvc is required")
			}

			modeValue, _ := cmd.Flags().GetString("mode")
			mode, err := parseExplorerMode(modeValue)
			if err != nil {
				return err
			}

			image, _ := cmd.Flags().GetString("image")
			port, _ := cmd.Flags().GetInt32("port")
			if port < 1 || port > 65535 {
				return fmt.Errorf("--port must be between 1 and 65535, got %d", port)
			}
			subPath, _ := cmd.Flags().GetString("sub-path")
			forceRW, _ := cmd.Flags().GetBool("force-rw")
			idleTimeout, _ := cmd.Flags().GetString("idle-timeout")
			if err := validateDuration("--idle-timeout", idleTimeout); err != nil {
				return err
			}
			startupTimeout, _ := cmd.Flags().GetString("startup-timeout")
			if err := validateDuration("--startup-timeout", startupTimeout); err != nil {
				return err
			}
			labels, _ := cmd.Flags().GetStringToString("label")

			explorer := &pvcv1.PVCExplorer{
				TypeMeta: metav1.TypeMeta{
					APIVersion: pvcv1.GroupVersion.String(),
					Kind:       "PVCExplorer",
				},
				ObjectMeta: metav1.ObjectMeta{
					Name:      name,
					Namespace: ns,
				},
				Spec: pvcv1.PVCExplorerSpec{
					PVCName:        pvcName,
					SubPath:        subPath,
					Mode:           mode,
					Image:          image,
					Port:           port,
					ForceRW:        forceRW,
					ExplorerLabels: labels,
					Scaling: pvcv1.ScalingSpec{
						IdleTimeout:    idleTimeout,
						StartupTimeout: startupTimeout,
					},
				},
			}

			dryRun, _ := cmd.Flags().GetBool("dry-run")
			output, _ := cmd.Flags().GetString("output")
			if dryRun && output == "" {
				output = outputYAML
			}
			switch output {
			case "", "yaml", "json":
			default:
				return fmt.Errorf("unsupported output format %q (supported: yaml, json)", output)
			}

			ctx, cancel, err := commandContext(cmd)
			if err != nil {
				return err
			}
			defer cancel()

			if !dryRun {
				k8s, err := getK8s()
				if err != nil {
					return err
				}
				if err := k8s.CreateExplorer(ctx, explorer); err != nil {
					return err
				}
			}

			if output != "" {
				return printExplorer(cmd, explorer, output)
			}

			if dryRun {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "PVCExplorer %s/%s validated (dry run)\n", ns, name)
				return nil
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "PVCExplorer %s/%s created\n", ns, name)
			return nil
		},
	}

	cmd.Flags().String("pvc", "", "Name of the PersistentVolumeClaim to explore (required)")
	cmd.Flags().String("mode", string(pvcv1.ExplorerModeScaledToZero), "Explorer mode: ScaledToZero or Deployment")
	cmd.Flags().String("image", "", "Agent container image (defaults to the controller default)")
	cmd.Flags().Int32("port", 8081, "Agent HTTP port")
	cmd.Flags().String("sub-path", "", "Sub-directory of the PVC to mount")
	cmd.Flags().Bool("force-rw", true, "Mount the PVC read-write when no consumers are present")
	cmd.Flags().String("idle-timeout", "10m", "Idle timeout before scaling the agent to zero")
	cmd.Flags().String("startup-timeout", "60s", "Startup timeout waiting for the agent to become healthy")
	cmd.Flags().StringToString("label", nil, "Extra labels to propagate to the agent Deployment and pods (key=value, repeatable)")
	cmd.Flags().Bool("dry-run", false, "Print the generated PVCExplorer without creating it")
	cmd.Flags().StringP("output", "o", "", "Output format for the generated PVCExplorer: yaml or json")
	return cmd
}

func parseExplorerMode(value string) (pvcv1.ExplorerMode, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case strings.ToLower(string(pvcv1.ExplorerModeScaledToZero)), "scaled-to-zero", "scaledtozero":
		return pvcv1.ExplorerModeScaledToZero, nil
	case strings.ToLower(string(pvcv1.ExplorerModeDeployment)), "deployment":
		return pvcv1.ExplorerModeDeployment, nil
	default:
		return "", fmt.Errorf("invalid --mode %q (supported: ScaledToZero, Deployment)", value)
	}
}

func validateDuration(flag, value string) error {
	if value == "" {
		return nil
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		return fmt.Errorf("invalid %s %q: %w", flag, value, err)
	}
	if d <= 0 {
		return fmt.Errorf("%s must be positive, got %q", flag, value)
	}
	return nil
}

func printExplorer(cmd *cobra.Command, explorer *pvcv1.PVCExplorer, format string) error {
	switch format {
	case "yaml":
		data, err := sigsyaml.Marshal(explorer)
		if err != nil {
			return fmt.Errorf("marshal yaml: %w", err)
		}
		_, err = cmd.OutOrStdout().Write(data)
		return err
	case "json":
		data, err := json.MarshalIndent(explorer, "", "  ")
		if err != nil {
			return fmt.Errorf("marshal json: %w", err)
		}
		data = append(data, '\n')
		_, err = cmd.OutOrStdout().Write(data)
		return err
	default:
		return fmt.Errorf("unsupported output format %q", format)
	}
}
