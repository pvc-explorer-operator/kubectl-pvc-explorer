package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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

type fakeLister struct {
	files map[string][]pvclient.FileEntry
	dirs  map[string]bool
	calls []string
}

func (f *fakeLister) ListFiles(_ context.Context, p string) (*pvclient.ListResponse, error) {
	f.calls = append(f.calls, p)
	if entries, ok := f.files[p]; ok {
		return &pvclient.ListResponse{Path: p, Entries: entries}, nil
	}
	return nil, errors.New("not found")
}

func TestLsRecursiveFlagExists(t *testing.T) {
	cmd := NewLsCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called for flag check")
		return nil, nil
	})
	f := cmd.Flags().Lookup("recursive")
	if f == nil {
		t.Fatal("expected --recursive flag")
	}
	if f.Shorthand != "R" {
		t.Fatalf("expected -R shorthand, got %q", f.Shorthand)
	}
}

func TestListFilesRecursive(t *testing.T) {
	lister := &fakeLister{files: map[string][]pvclient.FileEntry{
		"/data": {
			{Name: "README.md", Size: 42},
			{Name: "sub", IsDir: true},
		},
		"/data/sub": {
			{Name: "nested", Size: 7},
			{Name: "deep", IsDir: true},
		},
		"/data/sub/deep": {
			{Name: "file.txt", Size: 3},
		},
	}}
	resp, err := listFilesRecursive(context.Background(), lister, "/data")
	if err != nil {
		t.Fatalf("listFilesRecursive: %v", err)
	}
	var names []string
	for _, e := range resp.Entries {
		names = append(names, e.Name)
	}
	want := []string{"README.md", "sub", "sub/nested", "sub/deep", "sub/deep/file.txt"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("names = %v, want %v", names, want)
	}
	if len(lister.calls) != 3 || lister.calls[0] != "/data" || lister.calls[1] != "/data/sub" || lister.calls[2] != "/data/sub/deep" {
		t.Fatalf("unexpected list calls: %v", lister.calls)
	}

	var out bytes.Buffer
	if err := renderFileList(&out, "/data", resp, outputDefault); err != nil {
		t.Fatalf("render: %v", err)
	}
	got := out.String()
	for _, wantSub := range []string{"sub/nested", "sub/deep/file.txt"} {
		if !strings.Contains(got, wantSub) {
			t.Fatalf("recursive output missing %q:\n%s", wantSub, got)
		}
	}
}

func TestListFilesRecursiveError(t *testing.T) {
	lister := &fakeLister{files: map[string][]pvclient.FileEntry{
		"/data": {{Name: "sub", IsDir: true}},
	}}
	if _, err := listFilesRecursive(context.Background(), lister, "/data"); err == nil || !strings.Contains(err.Error(), "list /data/sub") {
		t.Fatalf("expected subdir listing error, got %v", err)
	}
}

func TestLsLongAndAllFlags(t *testing.T) {
	cmd := NewLsCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called for flag check")
		return nil, nil
	})
	if f := cmd.Flags().Lookup("long"); f == nil || f.Shorthand != "l" {
		t.Fatalf("expected -l/--long flag, got %+v", f)
	}
	if f := cmd.Flags().Lookup("all"); f == nil || f.Shorthand != "a" {
		t.Fatalf("expected -a/--all flag, got %+v", f)
	}
	cmd.SetArgs([]string{"demo", "/data", "-la"})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	// Parsing should accept the combined -la shorthand; execution stops at getK8s.
	err := cmd.ParseFlags([]string{"-la"})
	if err != nil {
		t.Fatalf("ParseFlags -la: %v", err)
	}
	long, _ := cmd.Flags().GetBool("long")
	all, _ := cmd.Flags().GetBool("all")
	if !long || !all {
		t.Fatalf("expected long=%v all=%v, both true", long, all)
	}
}

func TestRenderFileListLong(t *testing.T) {
	resp := &pvclient.ListResponse{
		Path: "/data",
		Entries: []pvclient.FileEntry{
			{
				Name:    "README.md",
				Size:    42,
				ModTime: "2026-01-02T03:04:05Z",
				Mode:    "-rw-r--r--",
				Owner:   "alice",
				Group:   "staff",
			},
			{
				Name:    "sub",
				IsDir:   true,
				ModTime: "2026-01-02T03:04:05Z",
				Mode:    "drwxr-xr-x",
				Owner:   "bob",
				Group:   "wheel",
			},
		},
	}
	var out bytes.Buffer
	if err := renderFileListWithOptions(&out, "/data", resp, lsRenderOptions{long: true}); err != nil {
		t.Fatalf("render: %v", err)
	}
	got := out.String()
	for _, want := range []string{
		"PERMISSIONS", "OWNER", "GROUP", "SIZE", "MODIFIED", "NAME",
		"-rw-r--r--", "alice", "staff", "42", "README.md",
		"drwxr-xr-x", "bob", "wheel", "sub",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("long output missing %q:\n%s", want, got)
		}
	}
}

func TestRenderFileListLongMissingMetadata(t *testing.T) {
	var out bytes.Buffer
	if err := renderFileListWithOptions(&out, "/data", testFileListResponse(), lsRenderOptions{long: true}); err != nil {
		t.Fatalf("render: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "-") {
		t.Fatalf("expected fallback dashes in long output:\n%s", got)
	}
	if !strings.Contains(got, "README.md") || !strings.Contains(got, "2026-01-02T03:04:05Z") {
		t.Fatalf("long output missing file fields:\n%s", got)
	}
}

func TestHumanSize(t *testing.T) {
	tests := []struct {
		n    int64
		want string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1024, "1.0 KB"},
		{1536, "1.5 KB"},
		{1024 * 1024, "1.0 MB"},
		{3 * 1024 * 1024 * 1024, "3.0 GB"},
	}
	for _, tt := range tests {
		if got := humanSize(tt.n); got != tt.want {
			t.Errorf("humanSize(%d) = %q, want %q", tt.n, got, tt.want)
		}
	}
}

func TestLsHumanFlagAndRender(t *testing.T) {
	cmd := NewLsCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called for flag check")
		return nil, nil
	})
	if f := cmd.Flags().Lookup("human"); f == nil || f.Shorthand != "h" {
		t.Fatalf("expected -h/--human flag, got %+v", f)
	}
	if err := cmd.ParseFlags([]string{"-lh"}); err != nil {
		t.Fatalf("ParseFlags -lh: %v", err)
	}
	long, _ := cmd.Flags().GetBool("long")
	human, _ := cmd.Flags().GetBool("human")
	if !long || !human {
		t.Fatalf("expected long=%v human=%v, both true", long, human)
	}

	resp := &pvclient.ListResponse{Entries: []pvclient.FileEntry{
		{Name: "big.bin", Size: 1536, ModTime: "2026-01-02T03:04:05Z"},
		{Name: "dir", IsDir: true},
	}}
	for _, longMode := range []bool{false, true} {
		var out bytes.Buffer
		if err := renderFileListWithOptions(&out, "/data", resp, lsRenderOptions{long: longMode, human: true}); err != nil {
			t.Fatalf("render: %v", err)
		}
		got := out.String()
		if !strings.Contains(got, "1.5 KB") {
			t.Fatalf("long=%v output missing human size:\n%s", longMode, got)
		}
		if strings.Contains(got, "1536") {
			t.Fatalf("long=%v output should not contain raw bytes:\n%s", longMode, got)
		}
		if !strings.Contains(got, "dir") {
			t.Fatalf("long=%v output missing dir:\n%s", longMode, got)
		}
	}
}
