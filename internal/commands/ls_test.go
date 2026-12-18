package commands

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	pvclient "github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	sigsyaml "sigs.k8s.io/yaml"
)

func testFileListResponse() *pvclient.ListResponse {
	return &pvclient.ListResponse{
		Path: "/data",
		Entries: []pvclient.FileEntry{
			{Name: "README.md", Size: 42, ModTime: "2026-01-02T03:04:05Z"},
			{Name: "sub", IsDir: true, ModTime: "2026-01-02T03:04:05Z"},
		},
	}
}

func TestRenderFileListDefault(t *testing.T) {
	var out bytes.Buffer
	if err := renderFileList(&out, "/data", testFileListResponse(), outputDefault); err != nil {
		t.Fatalf("render: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "NAME") || !strings.Contains(got, "README.md") || !strings.Contains(got, "dir") {
		t.Fatalf("unexpected default output:\n%s", got)
	}
	if strings.Contains(got, "PATH") {
		t.Fatalf("default output should not include wide columns:\n%s", got)
	}
}

func TestRenderFileListWide(t *testing.T) {
	var out bytes.Buffer
	if err := renderFileList(&out, "/data", testFileListResponse(), outputWide); err != nil {
		t.Fatalf("render: %v", err)
	}
	got := out.String()
	for _, want := range []string{"PATH", "/data/README.md", "/data/sub"} {
		if !strings.Contains(got, want) {
			t.Fatalf("wide output missing %q:\n%s", want, got)
		}
	}
}

func TestRenderFileListJSON(t *testing.T) {
	var out bytes.Buffer
	if err := renderFileList(&out, "/data", testFileListResponse(), outputJSON); err != nil {
		t.Fatalf("render: %v", err)
	}
	var got pvclient.ListResponse
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out.String())
	}
	if got.Path != "/data" || len(got.Entries) != 2 || got.Entries[1].Name != "sub" {
		t.Fatalf("unexpected json response: %+v", got)
	}
}

func TestRenderFileListYAML(t *testing.T) {
	var out bytes.Buffer
	if err := renderFileList(&out, "/data", testFileListResponse(), outputYAML); err != nil {
		t.Fatalf("render: %v", err)
	}
	var got pvclient.ListResponse
	if err := sigsyaml.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("invalid yaml: %v\n%s", err, out.String())
	}
	if got.Path != "/data" || len(got.Entries) != 2 || got.Entries[0].Size != 42 {
		t.Fatalf("unexpected yaml response: %+v", got)
	}
}

func TestLsOutputInvalid(t *testing.T) {
	cmd := NewLsCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called for invalid output format")
		return nil, nil
	})
	cmd.SetArgs([]string{"demo", "-o", "table"})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true

	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error for unsupported output format")
	}
}
