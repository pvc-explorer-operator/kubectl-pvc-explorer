package commands

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
)

type fakeRemote struct {
	files   map[string][]byte
	dirs    map[string]bool
	uploads []string
	mkdirs  []string
	closes  int
}

func newFakeRemote() *fakeRemote {
	return &fakeRemote{
		files: map[string][]byte{},
		dirs:  map[string]bool{"/": true},
	}
}

func cleanRemote(p string) string {
	return path.Clean("/" + strings.TrimPrefix(p, "/"))
}

func (f *fakeRemote) ensureDir(p string) {
	p = cleanRemote(p)
	for {
		f.dirs[p] = true
		if p == "/" {
			return
		}
		p = path.Dir(p)
	}
}

func (f *fakeRemote) UploadFile(_ context.Context, dir, localPath string) error {
	data, err := os.ReadFile(localPath)
	if err != nil {
		return err
	}
	name := filepath.Base(localPath)
	target := path.Join(cleanRemote(dir), name)
	f.ensureDir(path.Dir(target))
	f.files[target] = data
	f.uploads = append(f.uploads, dir+"|"+name)
	return nil
}

func (f *fakeRemote) DownloadFile(_ context.Context, p string) ([]byte, string, error) {
	clean := cleanRemote(p)
	if f.dirs[clean] {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		prefix := strings.TrimSuffix(clean, "/") + "/"
		if clean == "/" {
			prefix = "/"
		}
		var paths []string
		for name := range f.files {
			paths = append(paths, name)
		}
		sort.Strings(paths)
		for _, name := range paths {
			if !strings.HasPrefix(name, prefix) {
				continue
			}
			w, err := zw.Create(strings.TrimPrefix(name, prefix))
			if err != nil {
				return nil, "", err
			}
			if _, err := w.Write(f.files[name]); err != nil {
				return nil, "", err
			}
		}
		if err := zw.Close(); err != nil {
			return nil, "", err
		}
		return buf.Bytes(), `attachment; filename=archive.zip`, nil
	}
	data, ok := f.files[clean]
	if !ok {
		return nil, "", fmt.Errorf("download: 404 not found")
	}
	return data, `attachment; filename=` + path.Base(clean), nil
}

func (f *fakeRemote) ListFiles(_ context.Context, p string) (*client.ListResponse, error) {
	clean := cleanRemote(p)
	if !f.dirs[clean] {
		return nil, fmt.Errorf("list files: 404 not found")
	}
	resp := &client.ListResponse{Path: clean}
	seen := map[string]bool{}
	for name := range f.files {
		if path.Dir(name) == clean && !seen[path.Base(name)] {
			seen[path.Base(name)] = true
			resp.Entries = append(resp.Entries, client.FileEntry{Name: path.Base(name)})
		}
	}
	for dir := range f.dirs {
		if dir != clean && path.Dir(dir) == clean && !seen[path.Base(dir)] {
			seen[path.Base(dir)] = true
			resp.Entries = append(resp.Entries, client.FileEntry{Name: path.Base(dir), IsDir: true})
		}
	}
	return resp, nil
}

func (f *fakeRemote) Mkdir(_ context.Context, p string) error {
	clean := cleanRemote(p)
	f.mkdirs = append(f.mkdirs, clean)
	f.ensureDir(clean)
	return nil
}

func (f *fakeRemote) Close() {
	f.closes++
}

func fakeCpFactory(f *fakeRemote) cpAgentFactory {
	return func(context.Context, string, string) (cpAgent, error) {
		return f, nil
	}
}

func TestCpUploadDirectoryRecursive(t *testing.T) {
	src := t.TempDir()
	mustWrite(t, filepath.Join(src, "app.log"), "hello")
	mustWrite(t, filepath.Join(src, "sub", "error.log"), "boom")
	if err := os.Mkdir(filepath.Join(src, "empty"), 0755); err != nil {
		t.Fatal(err)
	}

	remote := newFakeRemote()
	var out bytes.Buffer
	if err := runCp(context.Background(), "ns", []string{src, "demo:/data"},
		cpOptions{recursive: true, out: &out}, fakeCpFactory(remote)); err != nil {
		t.Fatalf("runCp: %v", err)
	}

	base := "/data/" + filepath.Base(src)
	wantFiles := map[string]string{
		path.Join(base, "app.log"):          "hello",
		path.Join(base, "sub", "error.log"): "boom",
	}
	if len(remote.files) != len(wantFiles) {
		t.Fatalf("remote files = %v", remote.files)
	}
	for p, want := range wantFiles {
		if got := string(remote.files[p]); got != want {
			t.Fatalf("remote file %s = %q, want %q", p, got, want)
		}
	}
	for _, dir := range []string{base, path.Join(base, "sub"), path.Join(base, "empty")} {
		if !remote.dirs[dir] {
			t.Fatalf("expected remote directory %s to be created; dirs=%v", dir, remote.dirs)
		}
	}
	if remote.closes != 1 {
		t.Fatalf("expected agent close, got %d", remote.closes)
	}
	if !strings.Contains(out.String(), "Uploaded") {
		t.Fatalf("output missing upload message: %q", out.String())
	}
}

func TestCpUploadDirectoryRequiresRecursive(t *testing.T) {
	src := t.TempDir()
	mustWrite(t, filepath.Join(src, "a.txt"), "a")

	remote := newFakeRemote()
	err := runCp(context.Background(), "ns", []string{src, "demo:/data"},
		cpOptions{out: &bytes.Buffer{}}, fakeCpFactory(remote))
	if err == nil || !strings.Contains(err.Error(), "-r/--recursive") {
		t.Fatalf("expected recursive error, got %v", err)
	}
	if len(remote.uploads) != 0 || len(remote.mkdirs) != 0 {
		t.Fatalf("expected no remote changes, uploads=%v mkdirs=%v", remote.uploads, remote.mkdirs)
	}
	if remote.closes != 0 {
		t.Fatalf("expected agent not to be opened, got %d closes", remote.closes)
	}
}

func TestCpDownloadDirectoryRecursive(t *testing.T) {
	remote := newFakeRemote()
	remote.ensureDir("/data/logs/sub")
	remote.files["/data/logs/a.txt"] = []byte("alpha")
	remote.files["/data/logs/sub/b.txt"] = []byte("beta")
	remote.files["/data/other.txt"] = []byte("other")

	parent := t.TempDir()
	dst := filepath.Join(parent, "logs")
	var out bytes.Buffer
	if err := runCp(context.Background(), "ns", []string{"demo:/data/logs", dst},
		cpOptions{recursive: true, out: &out}, fakeCpFactory(remote)); err != nil {
		t.Fatalf("runCp: %v", err)
	}
	if got := mustRead(t, filepath.Join(dst, "a.txt")); got != "alpha" {
		t.Fatalf("a.txt = %q", got)
	}
	if got := mustRead(t, filepath.Join(dst, "sub", "b.txt")); got != "beta" {
		t.Fatalf("sub/b.txt = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dst, "other.txt")); !os.IsNotExist(err) {
		t.Fatalf("unexpected other.txt (err=%v)", err)
	}
	if !strings.Contains(out.String(), "Downloaded directory") {
		t.Fatalf("output missing directory message: %q", out.String())
	}
}

func TestCpDownloadDirectoryIntoExistingDir(t *testing.T) {
	remote := newFakeRemote()
	remote.ensureDir("/data/logs")
	remote.files["/data/logs/a.txt"] = []byte("alpha")

	destRoot := t.TempDir()
	if err := runCp(context.Background(), "ns", []string{"demo:/data/logs", destRoot},
		cpOptions{recursive: true, out: &bytes.Buffer{}}, fakeCpFactory(remote)); err != nil {
		t.Fatalf("runCp: %v", err)
	}
	if got := mustRead(t, filepath.Join(destRoot, "logs", "a.txt")); got != "alpha" {
		t.Fatalf("logs/a.txt = %q", got)
	}
}

func TestCpDownloadDirectoryRequiresRecursive(t *testing.T) {
	remote := newFakeRemote()
	remote.ensureDir("/data/logs")
	remote.files["/data/logs/a.txt"] = []byte("alpha")

	err := runCp(context.Background(), "ns", []string{"demo:/data/logs", t.TempDir()},
		cpOptions{out: &bytes.Buffer{}}, fakeCpFactory(remote))
	if err == nil || !strings.Contains(err.Error(), "-r/--recursive") {
		t.Fatalf("expected recursive error, got %v", err)
	}
	if remote.closes != 1 {
		t.Fatalf("expected agent close, got %d", remote.closes)
	}
}

func TestCpSingleFileUploadAndDownload(t *testing.T) {
	srcDir := t.TempDir()
	localFile := filepath.Join(srcDir, "hello.txt")
	mustWrite(t, localFile, "hello world")

	remote := newFakeRemote()
	var out bytes.Buffer
	if err := runCp(context.Background(), "ns", []string{localFile, "demo:/data/dir/"},
		cpOptions{out: &out}, fakeCpFactory(remote)); err != nil {
		t.Fatalf("upload: %v", err)
	}
	if got := string(remote.files["/data/dir/hello.txt"]); got != "hello world" {
		t.Fatalf("remote hello.txt = %q", got)
	}

	dstDir := t.TempDir()
	if err := runCp(context.Background(), "ns", []string{"demo:/data/dir/hello.txt", dstDir},
		cpOptions{out: &out}, fakeCpFactory(remote)); err != nil {
		t.Fatalf("download: %v", err)
	}
	if got := mustRead(t, filepath.Join(dstDir, "hello.txt")); got != "hello world" {
		t.Fatalf("downloaded hello.txt = %q", got)
	}
}

func TestCpDownloadRootDirectory(t *testing.T) {
	remote := newFakeRemote()
	remote.ensureDir("/sub")
	remote.files["/root.txt"] = []byte("root")
	remote.files["/sub/nested.txt"] = []byte("nested")

	dst := t.TempDir()
	if err := runCp(context.Background(), "ns", []string{"demo:/", dst},
		cpOptions{recursive: true, out: &bytes.Buffer{}}, fakeCpFactory(remote)); err != nil {
		t.Fatalf("runCp: %v", err)
	}
	if got := mustRead(t, filepath.Join(dst, "root.txt")); got != "root" {
		t.Fatalf("root.txt = %q", got)
	}
	if got := mustRead(t, filepath.Join(dst, "sub", "nested.txt")); got != "nested" {
		t.Fatalf("sub/nested.txt = %q", got)
	}
}

func TestExtractZipRejectsTraversal(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("../escape.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("bad")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if _, err := extractZip(buf.Bytes(), dst); err == nil {
		t.Fatal("expected traversal error")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dst), "escape.txt")); !os.IsNotExist(err) {
		t.Fatalf("archive escaped destination: %v", err)
	}
}

func TestCpMixedSourcesRejected(t *testing.T) {
	remote := newFakeRemote()
	err := runCp(context.Background(), "ns", []string{"demo:/a", "./local", "demo:/b"},
		cpOptions{out: &bytes.Buffer{}}, fakeCpFactory(remote))
	if err == nil || !strings.Contains(err.Error(), "mixed source types") {
		t.Fatalf("expected mixed source error, got %v", err)
	}
}

func TestNewCpCmdRecursiveFlag(t *testing.T) {
	cmd := NewCpCmd(func() (*client.K8sClient, error) {
		t.Fatal("getK8s should not be called for flag check")
		return nil, nil
	})
	f := cmd.Flags().Lookup("recursive")
	if f == nil {
		t.Fatal("expected --recursive flag")
	}
	if f.Shorthand != "r" {
		t.Fatalf("expected -r shorthand, got %q", f.Shorthand)
	}
}

func mustWrite(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
