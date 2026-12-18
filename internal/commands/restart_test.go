package commands

import (
	"testing"

	pvclient "github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
)

func TestRestartRequiresName(t *testing.T) {
	cmd := NewRestartCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called without a name")
		return nil, nil
	})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true

	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error when name is missing")
	}
}

func TestRestartRejectsExtraArgs(t *testing.T) {
	cmd := NewRestartCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called with extra args")
		return nil, nil
	})
	cmd.SetArgs([]string{"demo", "extra"})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true

	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error for extra arguments")
	}
}
