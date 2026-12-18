package commands

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func NewCpCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "cp <src>... <dst>",
		Short: "Copy files between local and PVCExplorer",
		Long: `Copy files. Remote paths use the format <name>:<path>.
Multiple sources are supported (shell globs expand automatically).
All sources must share the same type (all local or all remote).
If destination is just an explorer name (no colon), uploads to root.

Examples:
  kubectl pvc cp production-data:/data/file.txt ./local-file.txt
  kubectl pvc cp ./local-file.txt production-data:/data/
  kubectl pvc cp config/samples/* demo-cache -n demo`,
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)

			ctx, cancel, err := commandContext(cmd)
			if err != nil {
				return err
			}
			defer cancel()

			k8s, err := getK8s()
			if err != nil {
				return err
			}

			sources, dst := args[:len(args)-1], args[len(args)-1]

			allRemote := true
			for _, s := range sources {
				if !isRemote(s) {
					allRemote = false
					break
				}
			}

			if allRemote {
				return multiDownload(ctx, k8s, ns, sources, dst)
			}
			return multiUpload(ctx, k8s, ns, sources, dst)
		},
	}
}

func isRemote(s string) bool {
	return strings.Contains(s, ":")
}

func parseRemote(s string) (name, path string) {
	parts := strings.SplitN(s, ":", 2)
	return parts[0], parts[1]
}

func multiDownload(ctx context.Context, k8s *client.K8sClient, ns string, sources []string, dst string) error {
	for _, src := range sources {
		if !isRemote(src) {
			return fmt.Errorf("mixed source types: %q is not a remote path", src)
		}
		if err := download(ctx, k8s, ns, src, dst); err != nil {
			return err
		}
	}
	return nil
}

func download(ctx context.Context, k8s *client.K8sClient, ns, src, dst string) error {
	name, p := parseRemote(src)

	ac, err := client.NewAgentClient(ctx, k8s, ns, name)
	if err != nil {
		return err
	}
	defer ac.Close()

	data, disp, err := ac.DownloadFile(ctx, p)
	if err != nil {
		return err
	}

	out := dst
	if out == "" || out == "." {
		if strings.Contains(disp, "zip") {
			out = "archive.zip"
		} else {
			out = filepath.Base(p)
		}
	} else if info, staterr := os.Stat(out); staterr == nil && info.IsDir() {
		out = filepath.Join(out, filepath.Base(p))
	}

	if err := os.WriteFile(out, data, 0644); err != nil {
		return fmt.Errorf("write local file: %w", err)
	}
	fmt.Printf("Downloaded %s -> %s (%d bytes)\n", p, out, len(data))
	return nil
}

func multiUpload(ctx context.Context, k8s *client.K8sClient, ns string, sources []string, dst string) error {
	name, p := "", "/"

	if isRemote(dst) {
		name, p = parseRemote(dst)
	} else if len(sources) >= 1 {
		// bare explorer name — upload to root
		name = dst
	}

	for _, src := range sources {
		if isRemote(src) {
			return fmt.Errorf("mixed source types: %q is a remote path", src)
		}
		if err := upload(ctx, k8s, ns, src, name, p); err != nil {
			return err
		}
	}
	return nil
}

func upload(ctx context.Context, k8s *client.K8sClient, ns, src, name, dir string) error {
	info, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("stat local file: %w", err)
	}
	if info.IsDir() {
		return fmt.Errorf("directory upload not yet supported")
	}

	ac, err := client.NewAgentClient(ctx, k8s, ns, name)
	if err != nil {
		return err
	}
	defer ac.Close()

	if err := ac.UploadFile(ctx, dir, src); err != nil {
		return err
	}
	fmt.Printf("Uploaded %s -> %s:%s\n", src, name, dir)
	return nil
}
