package commands

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
)

type fakeCatReader struct {
	files map[string]string
	calls []string
}

func (f *fakeCatReader) CatFile(_ context.Context, p string) ([]byte, error) {
	f.calls = append(f.calls, p)
	data, ok := f.files[p]
	if !ok {
		return nil, errors.New("not found")
	}
	return []byte(data), nil
}

func TestCatSingleFile(t *testing.T) {
	reader := &fakeCatReader{files: map[string]string{"/a.txt": "alpha"}}
	var out bytes.Buffer
	if err := catFiles(context.Background(), reader, []string{"/a.txt"}, &out); err != nil {
		t.Fatalf("catFiles: %v", err)
	}
	if out.String() != "alpha" {
		t.Fatalf("output = %q", out.String())
	}
}

func TestCatMultipleFilesConcatenates(t *testing.T) {
	reader := &fakeCatReader{files: map[string]string{
		"/a.txt": "alpha",
		"/b.txt": "beta",
		"/c.txt": "gamma",
	}}
	var out bytes.Buffer
	if err := catFiles(context.Background(), reader, []string{"/a.txt", "/b.txt", "/c.txt"}, &out); err != nil {
		t.Fatalf("catFiles: %v", err)
	}
	if out.String() != "alphabetagamma" {
		t.Fatalf("output = %q", out.String())
	}
	if strings.Join(reader.calls, ",") != "/a.txt,/b.txt,/c.txt" {
		t.Fatalf("calls = %v", reader.calls)
	}
}

func TestCatMultipleFilesErrorsDoNotBlockRemaining(t *testing.T) {
	reader := &fakeCatReader{files: map[string]string{
		"/a.txt": "alpha",
		"/c.txt": "gamma",
	}}
	var out bytes.Buffer
	err := catFiles(context.Background(), reader, []string{"/a.txt", "/missing.txt", "/c.txt"}, &out)
	if err == nil || !strings.Contains(err.Error(), "/missing.txt") {
		t.Fatalf("expected missing file error, got %v", err)
	}
	if out.String() != "alphagamma" {
		t.Fatalf("output = %q, want alphagamma", out.String())
	}
	if strings.Join(reader.calls, ",") != "/a.txt,/missing.txt,/c.txt" {
		t.Fatalf("expected all paths attempted, calls = %v", reader.calls)
	}
}

func TestCatAllFilesFail(t *testing.T) {
	reader := &fakeCatReader{files: map[string]string{}}
	var out bytes.Buffer
	err := catFiles(context.Background(), reader, []string{"/one", "/two"}, &out)
	if err == nil {
		t.Fatal("expected errors")
	}
	if !strings.Contains(err.Error(), "/one") || !strings.Contains(err.Error(), "/two") {
		t.Fatalf("expected both errors joined, got %v", err)
	}
	if out.Len() != 0 {
		t.Fatalf("unexpected output %q", out.String())
	}
}

func TestCatRequiresPath(t *testing.T) {
	cmd := NewCatCmd(func() (*client.K8sClient, error) {
		t.Fatal("getK8s should not be called without paths")
		return nil, nil
	})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetArgs([]string{"demo"})
	if err := cmd.Execute(); err == nil {
		t.Fatal("expected arg validation error")
	}
}
