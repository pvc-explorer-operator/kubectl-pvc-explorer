package commands

import (
	"bytes"
	"strings"
	"testing"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	pvcv1 "github.com/pvc-explorer-operator/pvc-explorer/api/v1alpha1"
	sigsyaml "sigs.k8s.io/yaml"
)

func TestCreateDryRunYAML(t *testing.T) {
	var out bytes.Buffer
	cmd := NewCreateCmd(func() (*client.K8sClient, error) {
		t.Fatal("getK8s should not be called during dry-run")
		return nil, nil
	})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{
		"demo",
		"--pvc", "data",
		"--mode", "Deployment",
		"--image", "example/agent:dev",
		"--port", "9090",
		"--sub-path", "logs",
		"--force-rw=false",
		"--idle-timeout", "5m",
		"--startup-timeout", "30s",
		"--label", "team=platform",
		"--label", "env=dev",
		"--dry-run",
		"-o", "yaml",
	})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}

	var got pvcv1.PVCExplorer
	if err := sigsyaml.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal output: %v\n%s", err, out.String())
	}

	if got.APIVersion != "pvcexplorer.io/v1alpha1" || got.Kind != "PVCExplorer" {
		t.Fatalf("unexpected type meta: %+v", got.TypeMeta)
	}
	if got.Name != "demo" || got.Namespace != "default" {
		t.Fatalf("unexpected metadata: %+v", got.ObjectMeta)
	}
	spec := got.Spec
	if spec.PVCName != "data" || spec.Mode != pvcv1.ExplorerModeDeployment ||
		spec.Image != "example/agent:dev" || spec.Port != 9090 ||
		spec.SubPath != "logs" || spec.ForceRW {
		t.Fatalf("unexpected spec: %+v", spec)
	}
	if spec.Scaling.IdleTimeout != "5m" || spec.Scaling.StartupTimeout != "30s" {
		t.Fatalf("unexpected scaling: %+v", spec.Scaling)
	}
	if spec.ExplorerLabels["team"] != "platform" || spec.ExplorerLabels["env"] != "dev" {
		t.Fatalf("unexpected labels: %+v", spec.ExplorerLabels)
	}
}

func TestCreateDefaults(t *testing.T) {
	var out bytes.Buffer
	cmd := NewCreateCmd(func() (*client.K8sClient, error) { return nil, nil })
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"demo", "--pvc", "data", "--dry-run"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	var got pvcv1.PVCExplorer
	if err := sigsyaml.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal output: %v", err)
	}
	if got.Spec.Mode != pvcv1.ExplorerModeScaledToZero || got.Spec.Port != 8081 || !got.Spec.ForceRW {
		t.Fatalf("unexpected defaults: %+v", got.Spec)
	}
}

func TestCreateValidation(t *testing.T) {
	cases := [][]string{
		{"demo", "--dry-run"},
		{"demo", "--pvc", "data", "--mode", "bogus", "--dry-run"},
		{"demo", "--pvc", "data", "--port", "70000", "--dry-run"},
		{"demo", "--pvc", "data", "--idle-timeout", "nope", "--dry-run"},
		{"demo", "--pvc", "data", "--startup-timeout", "-1s", "--dry-run"},
	}
	for _, args := range cases {
		cmd := NewCreateCmd(func() (*client.K8sClient, error) { return nil, nil })
		cmd.SetArgs(args)
		err := cmd.Execute()
		if err == nil {
			t.Fatalf("expected error for args %v", args)
		}
		if strings.Contains(err.Error(), "panic") {
			t.Fatalf("unexpected panic error: %v", err)
		}
	}
}
