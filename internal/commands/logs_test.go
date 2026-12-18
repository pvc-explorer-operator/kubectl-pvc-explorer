package commands

import (
	"testing"

	pvclient "github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
)

func TestLogsOptionsFromFlagsDefault(t *testing.T) {
	cmd := NewLogsCmd(func() (*pvclient.K8sClient, error) { return nil, nil })
	opts, err := logsOptionsFromFlags(cmd)
	if err != nil {
		t.Fatalf("logsOptionsFromFlags: %v", err)
	}
	if opts.Follow || opts.Timestamps || opts.TailLines != nil {
		t.Fatalf("unexpected default options: %+v", opts)
	}
}

func TestLogsOptionsFromFlags(t *testing.T) {
	cmd := NewLogsCmd(func() (*pvclient.K8sClient, error) { return nil, nil })
	for _, kv := range [][2]string{
		{"follow", "true"},
		{"timestamps", "true"},
		{"tail", "25"},
	} {
		if err := cmd.Flags().Set(kv[0], kv[1]); err != nil {
			t.Fatal(err)
		}
	}
	opts, err := logsOptionsFromFlags(cmd)
	if err != nil {
		t.Fatalf("logsOptionsFromFlags: %v", err)
	}
	if !opts.Follow || !opts.Timestamps || opts.TailLines == nil || *opts.TailLines != 25 {
		t.Fatalf("unexpected options: %+v", opts)
	}
}

func TestLogsInvalidTail(t *testing.T) {
	cmd := NewLogsCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called for invalid --tail")
		return nil, nil
	})
	cmd.SetArgs([]string{"demo", "--tail", "-5"})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true

	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error for tail < -1")
	}
}
