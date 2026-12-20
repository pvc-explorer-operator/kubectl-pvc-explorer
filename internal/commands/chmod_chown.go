package commands

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func NewChmodCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "chmod <name> <path> <mode>",
		Short: "Change permissions of a file or directory in a PVCExplorer",
		Long: `Change permissions of a file or directory in a PVCExplorer's mounted PVC.

Mode must be an octal permission mask such as 755 or 0644.`,
		Args: cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)
			name := args[0]
			p := args[1]
			mode := strings.TrimSpace(args[2])
			if parsed, err := strconv.ParseUint(mode, 8, 32); mode == "" || err != nil || parsed > 0o777 {
				return fmt.Errorf("invalid mode %q (expected octal permissions, e.g. 755 or 0644)", args[2])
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

			ac, err := client.NewAgentClient(ctx, k8s, ns, name)
			if err != nil {
				return err
			}
			defer ac.Close()

			if err := ac.Chmod(ctx, p, mode); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Changed mode of %q to %s in PVCExplorer %s/%s\n", p, mode, ns, name)
			return nil
		},
	}
}

func NewChownCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "chown <name> <path> <uid>[:<gid>]",
		Short: "Change ownership of a file or directory in a PVCExplorer",
		Long: `Change ownership of a file or directory in a PVCExplorer's mounted PVC.

Ownership is specified as numeric IDs: UID changes the owner and leaves the
group unchanged; UID:GID changes both.`,
		Args: cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)
			name := args[0]
			p := args[1]
			uid, gid, err := parseChownSpec(args[2])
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

			ac, err := client.NewAgentClient(ctx, k8s, ns, name)
			if err != nil {
				return err
			}
			defer ac.Close()

			if err := ac.Chown(ctx, p, uid, gid); err != nil {
				return err
			}
			if gid < 0 {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Changed owner of %q to uid %d in PVCExplorer %s/%s\n", p, uid, ns, name)
			} else {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Changed owner of %q to %d:%d in PVCExplorer %s/%s\n", p, uid, gid, ns, name)
			}
			return nil
		},
	}
}

func parseChownSpec(spec string) (uid, gid int, err error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return 0, 0, fmt.Errorf("ownership is required (expected <uid> or <uid>:<gid>)")
	}
	parts := strings.Split(spec, ":")
	if len(parts) > 2 {
		return 0, 0, fmt.Errorf("invalid ownership %q (expected <uid> or <uid>:<gid>)", spec)
	}
	uidVal, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil || uidVal < 0 {
		return 0, 0, fmt.Errorf("invalid uid in %q (expected non-negative integer)", spec)
	}
	if len(parts) == 1 {
		return uidVal, -1, nil
	}
	gidVal, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil || gidVal < 0 {
		return 0, 0, fmt.Errorf("invalid gid in %q (expected non-negative integer)", spec)
	}
	return uidVal, gidVal, nil
}
