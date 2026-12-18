package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	pvclient "github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
)

func TestHumanBytes(t *testing.T) {
	tests := []struct {
		n    uint64
		want string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1024, "1.0 KiB"},
		{1536, "1.5 KiB"},
		{10 * 1024 * 1024, "10.0 MiB"},
		{10 * 1024 * 1024 * 1024, "10.0 GiB"},
		{1024 * 1024 * 1024 * 1024, "1.0 TiB"},
	}
	for _, tt := range tests {
		if got := humanBytes(tt.n); got != tt.want {
			t.Fatalf("humanBytes(%d) = %q, want %q", tt.n, got, tt.want)
		}
	}
}

func TestRenderSpaceHuman(t *testing.T) {
	info := &pvclient.SpaceInfo{
		Used:  1536,
		Total: 10 * 1024 * 1024 * 1024,
		Free:  10*1024*1024*1024 - 1536,
	}
	var out bytes.Buffer
	if err := renderSpace(&out, info, outputDefault); err != nil {
		t.Fatalf("renderSpace: %v", err)
	}
	got := out.String()
	for _, want := range []string{"USED", "TOTAL", "FREE", "1.5 KiB", "10.0 GiB"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected output to contain %q, got:\n%s", want, got)
		}
	}
}

func TestRenderSpaceJSON(t *testing.T) {
	info := &pvclient.SpaceInfo{Used: 100, Total: 1000, Free: 900}
	var out bytes.Buffer
	if err := renderSpace(&out, info, outputJSON); err != nil {
		t.Fatalf("renderSpace: %v", err)
	}
	var got pvclient.SpaceInfo
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out.String())
	}
	if got != *info {
		t.Fatalf("unexpected space info: %+v", got)
	}
}

func TestRenderSpaceYAML(t *testing.T) {
	info := &pvclient.SpaceInfo{Used: 100, Total: 1000, Free: 900}
	var out bytes.Buffer
	if err := renderSpace(&out, info, outputYAML); err != nil {
		t.Fatalf("renderSpace: %v", err)
	}
	got := out.String()
	for _, want := range []string{"used: 100", "total: 1000", "free: 900"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected output to contain %q, got:\n%s", want, got)
		}
	}
}

func TestSpaceRequiresName(t *testing.T) {
	cmd := NewSpaceCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called without a name")
		return nil, nil
	})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true

	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error when name is missing")
	}
}

func TestSpaceRejectsExtraArgs(t *testing.T) {
	cmd := NewSpaceCmd(func() (*pvclient.K8sClient, error) {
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

func TestSpaceRejectsUnsupportedOutput(t *testing.T) {
	cmd := NewSpaceCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called with invalid output")
		return nil, nil
	})
	cmd.SetArgs([]string{"demo", "-o", "wide"})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true

	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error for unsupported output format")
	}
}

func TestSpaceHasDfAlias(t *testing.T) {
	cmd := NewSpaceCmd(func() (*pvclient.K8sClient, error) { return nil, nil })
	if !cmd.HasAlias("df") {
		t.Fatal("expected space command to have df alias")
	}
}

func TestSpacePropagatesK8sError(t *testing.T) {
	cmd := NewSpaceCmd(func() (*pvclient.K8sClient, error) {
		return nil, errors.New("k8s boom")
	})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetArgs([]string{"demo"})

	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "k8s boom") {
		t.Fatalf("expected k8s error, got %v", err)
	}
}
