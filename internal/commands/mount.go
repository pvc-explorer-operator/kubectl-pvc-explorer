package commands

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/hanwen/go-fuse/v2/fuse/nodefs"
	"github.com/hanwen/go-fuse/v2/fuse/pathfs"
	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/pvcfs"
	pvcv1 "github.com/pvc-explorer-operator/pvc-explorer/api/v1alpha1"
	"github.com/spf13/cobra"
	corev1 "k8s.io/api/core/v1"
)

func NewMountCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mount <name> <mountpoint>",
		Short: "Mount PVC contents via FUSE (experimental)",
		Long: `Mount PVC contents via FUSE at a local mount point.

EXPERIMENTAL — this feature may change in future releases.

Requires macFUSE or FUSE-T (macOS) or libfuse (Linux).
  macOS macFUSE: https://github.com/macfuse/macfuse/wiki/Getting-Started
  macOS FUSE-T:  https://www.fuse-t.org/

Examples:
  kubectl pvc mount demo-data /mnt/pvc -n demo
  ls /mnt/pvc
  cat /mnt/pvc/file.txt
  umount /mnt/pvc

Multiple mounts can run concurrently, each at its own isolated mount point.
Mounting over a mount point already owned by a live mount process is rejected.

Use --readwrite to force a read-write mount even when the explorer is
currently mounted read-only. This is not supported for read-only PVCs
(access mode ReadOnlyMany).`,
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

			readwrite, _ := cmd.Flags().GetBool("readwrite")
			readonly, err := mountReadOnly(e, readwrite)
			if err != nil {
				return err
			}
			if readonly {
				fmt.Println("   mounted read-only")
			} else if readwrite {
				fmt.Println("   forcing read-write mount")
			}

			ac, err := client.NewAgentClient(ctx, k8s, ns, name)
			if err != nil {
				return err
			}
			defer ac.Close()

			if readwrite {
				if err := ac.SetForceRW(ctx, true); err != nil {
					return fmt.Errorf("enable read-write mode on agent: %w", err)
				}
			}

			if err := prepareMountpoint(mountpoint); err != nil {
				return err
			}

			state, err := acquireMountState(mountpoint, ns+"/"+name, os.Getpid(), processAlive, unmountMountpoint)
			if err != nil {
				return err
			}
			defer state.Release()

			timeout, _ := cmd.Flags().GetDuration(timeoutFlag)
			cacheTTL, _ := cmd.Flags().GetDuration("cache-ttl")
			if cacheTTL < 0 {
				return fmt.Errorf("--cache-ttl must be >= 0")
			}
			pfs := pathfs.NewPathNodeFs(pvcfs.NewWithCacheTTL(ac, readonly, timeout, cacheTTL), nil)

			server, _, err := nodefs.MountRoot(mountpoint, pfs.Root(), &nodefs.Options{})
			if err != nil {
				return fmt.Errorf("mount: %w", err)
			}
			defer func() {
				_ = server.Unmount()
			}()

			fmt.Printf("\nMounted %s/%s at %s\n", ns, name, mountpoint)
			printIdleInfo(e)
			fmt.Println("Press Ctrl+C to unmount")

			sigCh := make(chan os.Signal, 1)
			signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
			defer signal.Stop(sigCh)

			go func() {
				<-sigCh
				fmt.Println("\nUnmounting...")
				_ = server.Unmount()
			}()

			server.Serve()
			return nil
		},
	}
	cmd.Flags().Bool("readwrite", false, "Force read-write mount even if the explorer is read-only")
	cmd.Flags().Duration("cache-ttl", pvcfs.DefaultCacheTTL, "Cache directory and file contents for this duration (0 disables caching)")
	return cmd
}

func prepareMountpoint(mountpoint string) error {
	if strings.TrimSpace(mountpoint) == "" {
		return fmt.Errorf("mountpoint is required")
	}
	if abs, err := filepath.Abs(mountpoint); err == nil && abs == string(filepath.Separator) {
		return fmt.Errorf("refusing to mount over filesystem root %q", abs)
	}
	if err := os.MkdirAll(mountpoint, 0755); err != nil {
		return fmt.Errorf("create mountpoint: %w", err)
	}
	info, err := os.Stat(mountpoint)
	if err != nil {
		return fmt.Errorf("stat mountpoint: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("mountpoint %s is not a directory", mountpoint)
	}
	return nil
}

func mountReadOnly(e *pvcv1.PVCExplorer, forceRW bool) (bool, error) {
	if !forceRW {
		return e.Status.Mount.ReadOnly, nil
	}
	if e.Status.Mount.AccessMode == string(corev1.ReadOnlyMany) {
		return false, fmt.Errorf("explorer %s/%s uses a read-only PVC (access mode %s); --readwrite is not supported",
			e.Namespace, e.Name, corev1.ReadOnlyMany)
	}
	return false, nil
}

var (
	macFUSEPath    = "/Library/Filesystems/macfuse.fs"
	fuseTPath      = "/Library/Filesystems/fuse-t.fs"
	linuxFUSEPaths = []string{"/usr/bin/fusermount", "/usr/bin/fusermount3"}
)

func checkFUSE() error {
	return detectFUSE(runtime.GOOS, func(p string) bool {
		_, err := os.Stat(p)
		return err == nil
	})
}

func detectFUSE(goos string, exists func(string) bool) error {
	switch goos {
	case "darwin":
		if exists(macFUSEPath) || exists(fuseTPath) {
			return nil
		}
		return fmt.Errorf("no FUSE implementation found — install macFUSE (https://github.com/macfuse/macfuse/wiki/Getting-Started) or FUSE-T (https://www.fuse-t.org/)")
	case "linux":
		for _, p := range linuxFUSEPaths {
			if exists(p) {
				return nil
			}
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
