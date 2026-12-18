package commands

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	pvclient "github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	sigsyaml "sigs.k8s.io/yaml"
)

func testAgentConfig() *pvclient.AgentConfig {
	return &pvclient.AgentConfig{
		ReadOnly:  true,
		ForceRW:   false,
		PVCWatch:  true,
		Cluster:   "prod",
		Namespace: "demo",
		PVC:       "data-pvc",
		Pod:       "data-pvc-agent-abc",
		Version:   "12345",
	}
}

func TestRenderAgentConfigDefault(t *testing.T) {
	var out bytes.Buffer
	if err := renderAgentConfig(&out, testAgentConfig(), outputDefault); err != nil {
		t.Fatalf("render: %v", err)
	}
	got := out.String()
	for _, want := range []string{"NAMESPACE:", "demo", "PVC:", "data-pvc", "POD:", "data-pvc-agent-abc", "READONLY:", "true", "VERSION:", "12345"} {
		if !strings.Contains(got, want) {
			t.Fatalf("default output missing %q:\n%s", want, got)
		}
	}
}

func TestRenderAgentConfigJSON(t *testing.T) {
	var out bytes.Buffer
	if err := renderAgentConfig(&out, testAgentConfig(), outputJSON); err != nil {
		t.Fatalf("render: %v", err)
	}
	var got pvclient.AgentConfig
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out.String())
	}
	if got.Namespace != "demo" || got.PVC != "data-pvc" || !got.ReadOnly || got.Version != "12345" {
		t.Fatalf("unexpected json response: %+v", got)
	}
}

func TestRenderAgentConfigYAML(t *testing.T) {
	var out bytes.Buffer
	if err := renderAgentConfig(&out, testAgentConfig(), outputYAML); err != nil {
		t.Fatalf("render: %v", err)
	}
	var got pvclient.AgentConfig
	if err := sigsyaml.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("invalid yaml: %v\n%s", err, out.String())
	}
	if got.Namespace != "demo" || got.PVC != "data-pvc" || !got.PVCWatch || got.Version != "12345" {
		t.Fatalf("unexpected yaml response: %+v", got)
	}
}

func TestInfoOutputInvalid(t *testing.T) {
	cmd := NewInfoCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called for invalid output format")
		return nil, nil
	})
	cmd.SetArgs([]string{"demo", "-o", "wide"})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true

	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error for unsupported output format")
	}
}
