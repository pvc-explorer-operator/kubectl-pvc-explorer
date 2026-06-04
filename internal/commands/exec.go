package commands

import (
	"fmt"
	"os"
	"os/exec"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func NewExecCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "exec <name> -- <command>",
		Short: "Execute a command in the agent pod",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)
			name := args[0]
			cmdArgs := args[1:]

			_, err := getK8s()
			if err != nil {
				return err
			}

			fmt.Fprintf(os.Stderr, "Exec into %s/%s...\n", ns, name)
			return kubectlExec(ns, name, cmdArgs)
		},
	}
}

func kubectlExec(ns, name string, args []string) error {
	kubectlArgs := []string{"exec", "-it", "-n", ns, "deployment/" + name, "--"}
	kubectlArgs = append(kubectlArgs, args...)

	c := exec.Command("kubectl", kubectlArgs...)
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	return c.Run()
}
