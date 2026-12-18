package commands

import (
	"bytes"
	"fmt"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

const linesFlag = "lines"

func NewHeadCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	return newHeadTailCmd(getK8s, "head", "Display the first lines of a file from a PVCExplorer", false)
}

func NewTailCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	return newHeadTailCmd(getK8s, "tail", "Display the last lines of a file from a PVCExplorer", true)
}

func newHeadTailCmd(getK8s func() (*client.K8sClient, error), verb, short string, tail bool) *cobra.Command {
	cmd := &cobra.Command{
		Use:   verb + " <name> <path>",
		Short: short,
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)
			name := args[0]
			p := args[1]

			n, _ := cmd.Flags().GetInt(linesFlag)
			if n < 0 {
				return fmt.Errorf("--%s must be non-negative, got %d", linesFlag, n)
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

			data, err := ac.CatFile(ctx, p)
			if err != nil {
				return err
			}

			if tail {
				data = tailLines(data, n)
			} else {
				data = headLines(data, n)
			}
			_, err = cmd.OutOrStdout().Write(data)
			return err
		},
	}

	cmd.Flags().IntP(linesFlag, "n", 10, "Number of lines to print")
	return cmd
}

// lineCount returns the number of lines in data. A trailing newline does not
// create an extra empty line.
func lineCount(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	count := bytes.Count(data, []byte{'\n'})
	if data[len(data)-1] != '\n' {
		count++
	}
	return count
}

// headLines returns the first n lines of data, preserving the original bytes
// and trailing-newline state.
func headLines(data []byte, n int) []byte {
	if n <= 0 || len(data) == 0 {
		return nil
	}
	if lineCount(data) <= n {
		return data
	}
	seen := 0
	for i, b := range data {
		if b == '\n' {
			seen++
			if seen == n {
				return data[:i+1]
			}
		}
	}
	return data
}

// tailLines returns the last n lines of data, preserving the original bytes
// and trailing-newline state.
func tailLines(data []byte, n int) []byte {
	if n <= 0 || len(data) == 0 {
		return nil
	}
	lines := lineCount(data)
	if lines <= n {
		return data
	}
	skip := lines - n
	seen := 0
	for i, b := range data {
		if b == '\n' {
			seen++
			if seen == skip {
				return data[i+1:]
			}
		}
	}
	return data
}
