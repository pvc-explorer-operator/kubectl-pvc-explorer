package commands

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	pvclient "github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func newTestRmCmd(getK8s func() (*pvclient.K8sClient, error)) *cobra.Command {
	cmd := NewRmCmd(getK8s)
	cmd.Flags().StringP("namespace", "n", "", "Kubernetes namespace")
	return cmd
}

func TestRmRequiresArgs(t *testing.T) {
	for _, args := range [][]string{{}, {"demo"}} {
		cmd := NewRmCmd(func() (*pvclient.K8sClient, error) {
			t.Fatal("getK8s should not be called with missing arguments")
			return nil, nil
		})
		cmd.SilenceErrors = true
		cmd.SilenceUsage = true
		cmd.SetArgs(args)

		if err := cmd.Execute(); err == nil {
			t.Fatalf("expected error for args %v", args)
		}
	}
}

func TestRmRejectsExtraArgs(t *testing.T) {
	cmd := NewRmCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called with extra args")
		return nil, nil
	})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetArgs([]string{"demo", "/data/file", "extra"})

	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error for extra arguments")
	}
}

func TestRmAbort(t *testing.T) {
	t.Setenv("PVC_EXPLORER_NAMESPACE", "")
	var out, errOut bytes.Buffer
	cmd := newTestRmCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called when deletion is aborted")
		return nil, nil
	})
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetIn(strings.NewReader("n\n"))
	cmd.SetArgs([]string{"demo", "/data/file", "-n", "other"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if !strings.Contains(errOut.String(), `Delete "/data/file" from PVCExplorer other/demo?`) {
		t.Fatalf("unexpected prompt: %q", errOut.String())
	}
	if !strings.Contains(out.String(), `Deletion of "/data/file" from PVCExplorer other/demo aborted`) {
		t.Fatalf("unexpected output: %q", out.String())
	}
}

func TestRmConfirmProceeds(t *testing.T) {
	t.Setenv("PVC_EXPLORER_NAMESPACE", "")
	var out, errOut bytes.Buffer
	cmd := newTestRmCmd(func() (*pvclient.K8sClient, error) {
		return nil, errors.New("k8s boom")
	})
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetIn(strings.NewReader("y\n"))
	cmd.SetArgs([]string{"demo", "/data/file"})

	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "k8s boom") {
		t.Fatalf("expected getK8s error after confirmation, got %v", err)
	}
}

func TestRmYesSkipsPrompt(t *testing.T) {
	t.Setenv("PVC_EXPLORER_NAMESPACE", "")
	var out, errOut bytes.Buffer
	cmd := newTestRmCmd(func() (*pvclient.K8sClient, error) {
		return nil, errors.New("k8s boom")
	})
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetIn(strings.NewReader("n\n"))
	cmd.SetArgs([]string{"demo", "/data/file", "--yes"})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true

	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "k8s boom") {
		t.Fatalf("expected getK8s error with --yes, got %v", err)
	}
	if errOut.Len() != 0 {
		t.Fatalf("expected no prompt with --yes, got %q", errOut.String())
	}
}
