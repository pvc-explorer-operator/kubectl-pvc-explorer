package commands

import (
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/hanwen/go-fuse/v2/fuse/nodefs"
	"github.com/hanwen/go-fuse/v2/fuse/pathfs"
	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/pvcfs"
	pvcv1 "github.com/pvc-explorer-operator/pvc-explorer/api/v1alpha1"
	"github.com/spf13/cobra"
)

func NewMountCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "mount <name> <mountpoint>",
		Short: "Mount PVC contents via FUSE (experimental)",
		Long: `Mount PVC contents via FUSE at a local mount point.

EXPERIMENTAL — this feature may change in future releases.

Requires macFUSE (macOS) or libfuse (Linux).
  macOS: https://github.com/macfuse/macfuse/wiki/Getting-Started

Examples:
  kubectl pvc mount demo-data /mnt/pvc -n demo
  ls /mnt/pvc
  cat /mnt/pvc/file.txt
  umount /mnt/pvc`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)
			name, mountpoint := args[0], args[1]

			if err := checkFUSE(); err != nil {
				return err
			}

			fmt.Println("⚠  mount is experimental — report issues at https://github.com/anomalyco/pvc-explorer-operator/issues")

			k8s, err := getK8s()
			if err != nil {
				return err
			}

			ctx, cancel, err := commandContext(cmd)
			if err != nil {
				return err
			}
			defer cancel()

			e, err := k8s.GetExplorer(ctx, ns, name)
			if err != nil {
				return err
			}

			readonly := e.Status.Mount.ReadOnly
			if readonly {
				fmt.Println("   mounted read-only")
			}

			ac, err := client.NewAgentClient(ctx, k8s, ns, name)
			if err != nil {
				return err
			}
			defer ac.Close()

			if err := os.MkdirAll(mountpoint, 0755); err != nil {
				return fmt.Errorf("create mountpoint: %w", err)
			}

			timeout, _ := cmd.Flags().GetDuration(timeoutFlag)
			pfs := pathfs.NewPathNodeFs(pvcfs.New(ac, readonly, timeout), nil)

			server, _, err := nodefs.MountRoot(mountpoint, pfs.Root(), &nodefs.Options{})
			if err != nil {
				return fmt.Errorf("mount: %w", err)
			}

			fmt.Printf("\nMounted %s/%s at %s\n", ns, name, mountpoint)
			printIdleInfo(e)
			fmt.Println("Press Ctrl+C to unmount")

			sigCh := make(chan os.Signal, 1)
			signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

			go func() {
				<-sigCh
				fmt.Println("\nUnmounting...")
				server.Unmount()
			}()

			server.Serve()
			return nil
		},
	}
}

func checkFUSE() error {
	switch runtime.GOOS {
	case "darwin":
		if _, err := os.Stat("/Library/Filesystems/macfuse.fs"); err == nil {
			return nil
		}
		return fmt.Errorf("macFUSE not found — install it from https://github.com/macfuse/macfuse/wiki/Getting-Started")
	case "linux":
		if _, err := os.Stat("/usr/bin/fusermount"); err == nil {
			return nil
		}
		if _, err := os.Stat("/usr/bin/fusermount3"); err == nil {
			return nil
		}
		return fmt.Errorf("libfuse not found — install it with your package manager (apt: fuse3, yum: fuse3)")
	}
	return nil
}

func printIdleInfo(e *pvcv1.PVCExplorer) {
	if e.Spec.Mode != pvcv1.ExplorerModeScaledToZero && e.Spec.Mode != "" {
		return
	}

	if e.Annotations == nil {
		return
	}

	raw, ok := e.Annotations["pvcexplorer.io/idle-deadline"]
	if !ok {
		return
	}

	deadline, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return
	}

	remaining := time.Until(deadline)
	if remaining <= 0 {
		fmt.Println("   idle deadline already passed — agent may sleep soon")
		return
	}

	mins := int(remaining.Minutes())
	secs := int(remaining.Seconds()) % 60
	if mins > 0 {
		fmt.Printf("   auto-sleep in %dm%ds (idle timeout)\n", mins, secs)
	} else {
		fmt.Printf("   auto-sleep in %ds (idle timeout)\n", secs)
	}
}
