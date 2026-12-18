package commands

import (
	"errors"
	"strings"
	"testing"

	pvclient "github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
)

func TestMvRequiresArgs(t *testing.T) {
	for _, args := range [][]string{{}, {"demo"}, {"demo", "/data/a"}} {
		cmd := NewMvCmd(func() (*pvclient.K8sClient, error) {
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

func TestMvRejectsExtraArgs(t *testing.T) {
	cmd := NewMvCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called with extra args")
		return nil, nil
	})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetArgs([]string{"demo", "/data/a", "/data/b", "extra"})

	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error for extra arguments")
	}
}

func TestMvPropagatesK8sError(t *testing.T) {
	cmd := NewMvCmd(func() (*pvclient.K8sClient, error) {
		return nil, errors.New("k8s boom")
	})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetArgs([]string{"demo", "/data/a", "/data/b"})

	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "k8s boom") {
		t.Fatalf("expected k8s error, got %v", err)
	}
}
