package commands

import (
	"fmt"
	"io"
	"path"
	"text/tabwriter"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func NewLsCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ls <name> [path]",
		Short: "List files in a PVCExplorer",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := getOutputFormat(cmd)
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

			ac, err := client.NewAgentClient(ctx, k8s, ns, name)
			if err != nil {
				return err
			}
			defer ac.Close()

			resp, err := ac.ListFiles(ctx, p)
			if err != nil {
				return err
			}

			return renderFileList(cmd.OutOrStdout(), p, resp, format)
		},
	}
	addOutputFlag(cmd, "Output format: wide, json, yaml")
	return cmd
}

func renderFileList(w io.Writer, p string, resp *client.ListResponse, format string) error {
	if resp == nil {
		resp = &client.ListResponse{}
	}
	if resp.Entries == nil {
		resp.Entries = []client.FileEntry{}
	}

	switch format {
	case outputJSON:
		return writeJSON(w, resp)
	case outputYAML:
		return writeYAML(w, resp)
	}

	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	if format == outputWide {
		fmt.Fprintln(tw, "NAME\tSIZE\tTYPE\tMODIFIED\tPATH")
	} else {
		fmt.Fprintln(tw, "NAME\tSIZE\tTYPE\tMODIFIED")
	}
	for _, e := range resp.Entries {
		typ := "file"
		if e.IsDir {
			typ = "dir"
		}
		size := fmt.Sprintf("%d", e.Size)
		if e.IsDir {
			size = "-"
		}
		if format == outputWide {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", e.Name, size, typ, e.ModTime, path.Join(p, e.Name))
		} else {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", e.Name, size, typ, e.ModTime)
		}
	}
	return tw.Flush()
}
