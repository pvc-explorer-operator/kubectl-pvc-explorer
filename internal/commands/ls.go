package commands

import (
	"context"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

type fileLister interface {
	ListFiles(ctx context.Context, p string) (*client.ListResponse, error)
}

type lsAgent interface {
	fileLister
	Close()
}

type lsAgentFactory func(ctx context.Context, k8s *client.K8sClient, ns, name string) (lsAgent, error)

func NewLsCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	return newLsCmd(getK8s, nil)
}

func newLsCmd(getK8s func() (*client.K8sClient, error), agentFactory lsAgentFactory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ls <name> [path]",
		Short: "List files in a PVCExplorer",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := getOutputFormat(cmd)
			if err != nil {
				return err
			}
			sortFlag, _ := cmd.Flags().GetString("sort")
			sortBy, err := parseSortKey(sortFlag)
			if err != nil {
				return err
			}

			ns := resolveNamespace(cmd)
			name := args[0]
			p := "/"
			if len(args) > 1 {
				p = args[1]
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

			factory := agentFactory
			if factory == nil {
				factory = func(ctx context.Context, k8s *client.K8sClient, ns, name string) (lsAgent, error) {
					return client.NewAgentClient(ctx, k8s, ns, name)
				}
			}
			ac, err := factory(ctx, k8s, ns, name)
			if err != nil {
				return err
			}
			defer ac.Close()

			recursive, _ := cmd.Flags().GetBool("recursive")
			long, _ := cmd.Flags().GetBool("long")
			human, _ := cmd.Flags().GetBool("human")
			var resp *client.ListResponse
			if recursive {
				resp, err = listFilesRecursive(ctx, ac, p)
			} else {
				resp, err = ac.ListFiles(ctx, p)
			}
			if err != nil {
				return err
			}

			return renderFileListWithOptions(cmd.OutOrStdout(), cleanRemotePath(p), resp, lsRenderOptions{
				format: format,
				long:   long,
				human:  human,
				sortBy: sortBy,
			})
		},
	}
	addOutputFlag(cmd, "Output format: wide, json, yaml")
	cmd.Flags().BoolP("recursive", "R", false, "List directories recursively")
	cmd.Flags().BoolP("long", "l", false, "Long format with permissions, owner, group, size, and mtime")
	cmd.Flags().BoolP("all", "a", false, "Show all entries (including hidden files)")
	cmd.Flags().BoolP("human", "h", false, "Human-readable sizes (e.g. 1.5 KB)")
	cmd.Flags().String("sort", "name", "Sort entries by name, size, or time")
	// Reserve --help without -h so -h can mean human-readable sizes.
	cmd.Flags().Bool("help", false, "help for ls")
	return cmd
}

// listFilesRecursive walks root depth-first and returns a flattened listing.
// Entry names are relative to root and use path prefixes for nested entries.
func listFilesRecursive(ctx context.Context, ac fileLister, root string) (*client.ListResponse, error) {
	root = cleanRemotePath(root)
	out := &client.ListResponse{Path: root, Entries: []client.FileEntry{}}
	var walk func(dir, rel string) error
	walk = func(dir, rel string) error {
		resp, err := ac.ListFiles(ctx, dir)
		if err != nil {
			return fmt.Errorf("list %s: %w", dir, err)
		}
		for _, e := range resp.Entries {
			relName := e.Name
			if rel != "" {
				relName = path.Join(rel, e.Name)
			}
			child := e
			child.Name = relName
			out.Entries = append(out.Entries, child)
			if e.IsDir {
				if err := walk(path.Join(dir, e.Name), relName); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(root, ""); err != nil {
		return nil, err
	}
	return out, nil
}

type lsRenderOptions struct {
	format string
	long   bool
	human  bool
	sortBy string
}

func parseSortKey(s string) (string, error) {
	key := strings.ToLower(strings.TrimSpace(s))
	if key == "" {
		key = "name"
	}
	switch key {
	case "name", "size", "time":
		return key, nil
	default:
		return "", fmt.Errorf("unsupported sort %q (supported: name, size, time)", s)
	}
}

func sortFileEntries(entries []client.FileEntry, by string) {
	key, err := parseSortKey(by)
	if err != nil {
		key = "name"
	}
	modTime := func(e client.FileEntry) time.Time {
		t, err := time.Parse(time.RFC3339Nano, e.ModTime)
		if err != nil {
			return time.Time{}
		}
		return t
	}
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		switch key {
		case "size":
			if a.Size != b.Size {
				return a.Size < b.Size
			}
		case "time":
			at, bt := modTime(a), modTime(b)
			if !at.Equal(bt) {
				return at.Before(bt)
			}
		}
		return a.Name < b.Name
	})
}

func humanSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB", "PB"}
	val := float64(n)
	for _, unit := range units {
		val /= 1024
		if val < 1024 || unit == units[len(units)-1] {
			return fmt.Sprintf("%.1f %s", val, unit)
		}
	}
	return fmt.Sprintf("%d B", n)
}

func renderFileList(w io.Writer, p string, resp *client.ListResponse, format string) error {
	return renderFileListWithOptions(w, p, resp, lsRenderOptions{format: format})
}

func formatSize(size int64, isDir, human bool) string {
	if isDir {
		return "-"
	}
	if human {
		return humanSize(size)
	}
	return fmt.Sprintf("%d", size)
}

func renderFileListWithOptions(w io.Writer, p string, resp *client.ListResponse, opts lsRenderOptions) error {
	if resp == nil {
		resp = &client.ListResponse{}
	}
	entries := make([]client.FileEntry, len(resp.Entries))
	copy(entries, resp.Entries)
	sortFileEntries(entries, opts.sortBy)
	ordered := *resp
	ordered.Entries = entries
	resp = &ordered
	if resp.Entries == nil {
		resp.Entries = []client.FileEntry{}
	}

	switch opts.format {
	case outputJSON:
		return writeJSON(w, resp)
	case outputYAML:
		return writeYAML(w, resp)
	}

	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	if opts.long {
		fmt.Fprintln(tw, "PERMISSIONS\tOWNER\tGROUP\tSIZE\tMODIFIED\tNAME")
		for _, e := range resp.Entries {
			size := formatSize(e.Size, e.IsDir, opts.human)
			mode := e.Mode
			if mode == "" {
				mode = e.Permissions
			}
			if mode == "" {
				mode = "-"
			}
			owner := e.Owner
			if owner == "" {
				owner = "-"
			}
			group := e.Group
			if group == "" {
				group = "-"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", mode, owner, group, size, e.ModTime, e.Name)
		}
		return tw.Flush()
	}

	if opts.format == outputWide {
		fmt.Fprintln(tw, "NAME\tSIZE\tTYPE\tMODIFIED\tPATH")
	} else {
		fmt.Fprintln(tw, "NAME\tSIZE\tTYPE\tMODIFIED")
	}
	for _, e := range resp.Entries {
		typ := "file"
		if e.IsDir {
			typ = "dir"
		}
		size := formatSize(e.Size, e.IsDir, opts.human)
		if opts.format == outputWide {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", e.Name, size, typ, e.ModTime, path.Join(p, e.Name))
		} else {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", e.Name, size, typ, e.ModTime)
		}
	}
	return tw.Flush()
}
