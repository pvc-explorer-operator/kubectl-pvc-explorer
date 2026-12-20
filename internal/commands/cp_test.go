package commands

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
)

type fakeRemote struct {
	mu           sync.Mutex
	files        map[string][]byte
	dirs         map[string]bool
	uploads      []string
	mkdirs       []string
	closes       int
	streamReads  int
	failUpload   error
	uploadHook   func([]byte) []byte
	downloadHook func(call int, data []byte) []byte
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
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureDirLocked(p)
}

func (f *fakeRemote) ensureDirLocked(p string) {
	p = cleanRemote(p)
	for {
		f.dirs[p] = true
		if p == "/" {
			return
		}
		p = path.Dir(p)
	}
}

func (f *fakeRemote) UploadStream(_ context.Context, dir, filename string, r io.Reader) error {
	f.mu.Lock()
	fail := f.failUpload
	hook := f.uploadHook
	f.mu.Unlock()
	if fail != nil {
		return fail
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if hook != nil {
		data = hook(data)
	}
	target := path.Join(cleanRemote(dir), filename)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureDirLocked(path.Dir(target))
	f.files[target] = data
	f.uploads = append(f.uploads, dir+"|"+filename)
	return nil
}

func (f *fakeRemote) UploadFile(ctx context.Context, dir, localPath string) error {
	file, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	return f.UploadStream(ctx, dir, filepath.Base(localPath), file)
}

func (f *fakeRemote) DownloadStream(_ context.Context, p string) (io.ReadCloser, string, error) {
	data, disp, err := f.DownloadFile(context.Background(), p)
	if err != nil {
		return nil, "", err
	}
	f.mu.Lock()
	f.streamReads++
	call := f.streamReads
	hook := f.downloadHook
	f.mu.Unlock()
	if hook != nil {
		data = hook(call, data)
	}
	return io.NopCloser(bytes.NewReader(data)), disp, nil
}

func (f *fakeRemote) DownloadFile(_ context.Context, p string) ([]byte, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	clean := cleanRemote(p)
	if f.dirs[clean] {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		prefix := strings.TrimSuffix(clean, "/") + "/"
		if clean == "/" {
			prefix = "/"
		}
		paths := make([]string, 0, len(f.files))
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
	f.mu.Lock()
	defer f.mu.Unlock()
	clean := cleanRemote(p)
	if !f.dirs[clean] {
		return nil, fmt.Errorf("list files: 404 not found")
	}
	resp := &client.ListResponse{Path: clean}
	seen := map[string]bool{}
	for name := range f.files {
		if path.Dir(name) == clean && !seen[path.Base(name)] {
			seen[path.Base(name)] = true
			resp.Entries = append(resp.Entries, client.FileEntry{
				Name: path.Base(name),
				Size: int64(len(f.files[name])),
			})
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
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mkdirs = append(f.mkdirs, clean)
	f.ensureDirLocked(clean)
	return nil
}

func (f *fakeRemote) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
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
	if _, _, err := extractZip(buf.Bytes(), dst, true); err == nil {
		t.Fatal("expected traversal error")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dst), "escape.txt")); !os.IsNotExist(err) {
		t.Fatalf("archive escaped destination: %v", err)
	}
}

func fakeNamedCpFactory(remotes map[string]*fakeRemote) cpAgentFactory {
	return func(_ context.Context, _, name string) (cpAgent, error) {
		r, ok := remotes[name]
		if !ok {
			return nil, fmt.Errorf("explorer %q is not running", name)
		}
		return r, nil
	}
}

func TestCpRemoteToRemoteExactPath(t *testing.T) {
	src := newFakeRemote()
	src.ensureDir("/data")
	src.files["/data/a.txt"] = []byte("payload")
	dst := newFakeRemote()

	var out bytes.Buffer
	err := runCp(context.Background(), "ns", []string{"source:/data/a.txt", "dest:/backup/renamed.txt"},
		cpOptions{out: &out}, fakeNamedCpFactory(map[string]*fakeRemote{"source": src, "dest": dst}))
	if err != nil {
		t.Fatalf("runCp: %v", err)
	}
	if got := string(dst.files["/backup/renamed.txt"]); got != "payload" {
		t.Fatalf("dest file = %q, want payload; files=%v", got, dst.files)
	}
	if src.streamReads != 1 {
		t.Fatalf("expected streaming read, got %d", src.streamReads)
	}
	if src.closes != 1 || dst.closes != 1 {
		t.Fatalf("closes src=%d dst=%d", src.closes, dst.closes)
	}
	if !strings.Contains(out.String(), "Copied source:/data/a.txt -> dest:/backup/renamed.txt (7 bytes)") {
		t.Fatalf("unexpected output: %q", out.String())
	}
}

func TestCpRemoteToRemoteDestinationDirectory(t *testing.T) {
	cases := []struct {
		name    string
		dstPath string
		prep    func(*fakeRemote)
	}{
		{"trailing slash", "/backup/", func(*fakeRemote) {}},
		{"existing directory", "/backup", func(r *fakeRemote) { r.ensureDir("/backup") }},
		{"root", "/", func(*fakeRemote) {}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := newFakeRemote()
			src.files["/data/a.txt"] = []byte("payload")
			dst := newFakeRemote()
			tc.prep(dst)

			err := runCp(context.Background(), "ns", []string{"source:/data/a.txt", "dest:" + tc.dstPath},
				cpOptions{out: &bytes.Buffer{}}, fakeNamedCpFactory(map[string]*fakeRemote{"source": src, "dest": dst}))
			if err != nil {
				t.Fatalf("runCp: %v", err)
			}
			if got := string(dst.files["/backup/a.txt"]); tc.dstPath != "/" && got != "payload" {
				t.Fatalf("dest file = %q, want payload; files=%v", got, dst.files)
			}
			if tc.dstPath == "/" && string(dst.files["/a.txt"]) != "payload" {
				t.Fatalf("root dest files=%v", dst.files)
			}
		})
	}
}

func TestCpRemoteToRemoteDirectoryRejected(t *testing.T) {
	src := newFakeRemote()
	src.ensureDir("/data/logs")
	dst := newFakeRemote()
	err := runCp(context.Background(), "ns", []string{"source:/data/logs", "dest:/backup/"},
		cpOptions{out: &bytes.Buffer{}}, fakeNamedCpFactory(map[string]*fakeRemote{"source": src, "dest": dst}))
	if err == nil || !strings.Contains(err.Error(), "is a directory") {
		t.Fatalf("expected directory error, got %v", err)
	}
	if len(dst.files) != 0 || len(dst.uploads) != 0 {
		t.Fatalf("destination modified: files=%v uploads=%v", dst.files, dst.uploads)
	}
	if src.closes != 1 || dst.closes != 1 {
		t.Fatalf("closes src=%d dst=%d", src.closes, dst.closes)
	}
}

func TestCpRemoteToRemoteUnreachable(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"source", []string{"missing:/data/a.txt", "dest:/backup/"}, "source missing"},
		{"destination", []string{"source:/data/a.txt", "missing:/backup/"}, "destination missing"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := newFakeRemote()
			src.files["/data/a.txt"] = []byte("payload")
			err := runCp(context.Background(), "ns", tc.args,
				cpOptions{out: &bytes.Buffer{}}, fakeNamedCpFactory(map[string]*fakeRemote{"source": src, "dest": newFakeRemote()}))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestCpRemoteToRemoteDownloadError(t *testing.T) {
	src := newFakeRemote()
	dst := newFakeRemote()
	err := runCp(context.Background(), "ns", []string{"source:/data/missing.txt", "dest:/backup/"},
		cpOptions{out: &bytes.Buffer{}}, fakeNamedCpFactory(map[string]*fakeRemote{"source": src, "dest": dst}))
	if err == nil || !strings.Contains(err.Error(), "download from source") {
		t.Fatalf("expected download error, got %v", err)
	}
	if src.closes != 1 || dst.closes != 1 {
		t.Fatalf("closes src=%d dst=%d", src.closes, dst.closes)
	}
}

func TestCpRemoteToRemoteUploadError(t *testing.T) {
	src := newFakeRemote()
	src.files["/data/a.txt"] = []byte("payload")
	dst := newFakeRemote()
	dst.failUpload = fmt.Errorf("disk full")
	err := runCp(context.Background(), "ns", []string{"source:/data/a.txt", "dest:/backup/"},
		cpOptions{out: &bytes.Buffer{}}, fakeNamedCpFactory(map[string]*fakeRemote{"source": src, "dest": dst}))
	if err == nil || !strings.Contains(err.Error(), "upload to destination") || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("expected upload error, got %v", err)
	}
}

func TestCpRemoteToRemoteMultipleSources(t *testing.T) {
	src := newFakeRemote()
	src.files["/a"] = []byte("a")
	src.files["/b"] = []byte("b")
	dst := newFakeRemote()
	err := runCp(context.Background(), "ns", []string{"source:/a", "source:/b", "dest:/backup/"},
		cpOptions{out: &bytes.Buffer{}}, fakeNamedCpFactory(map[string]*fakeRemote{"source": src, "dest": dst}))
	if err != nil {
		t.Fatalf("runCp: %v", err)
	}
	if string(dst.files["/backup/a"]) != "a" || string(dst.files["/backup/b"]) != "b" {
		t.Fatalf("dest files = %v", dst.files)
	}
}

func TestCpRemoteToRemoteMultipleSourcesNeedsDirectory(t *testing.T) {
	src := newFakeRemote()
	src.files["/a"] = []byte("a")
	src.files["/b"] = []byte("b")
	dst := newFakeRemote()
	err := runCp(context.Background(), "ns", []string{"source:/a", "source:/b", "dest:/backup/out.txt"},
		cpOptions{out: &bytes.Buffer{}}, fakeNamedCpFactory(map[string]*fakeRemote{"source": src, "dest": dst}))
	if err == nil || !strings.Contains(err.Error(), "existing directory") {
		t.Fatalf("expected destination directory error, got %v", err)
	}
	if len(dst.files) != 0 {
		t.Fatalf("destination modified: %v", dst.files)
	}
}

func TestCpRemoteGlobDownloadsMultiple(t *testing.T) {
	remote := newFakeRemote()
	remote.ensureDir("/logs")
	remote.files["/logs/a.log"] = []byte("a")
	remote.files["/logs/b.log"] = []byte("b")
	remote.files["/logs/c.txt"] = []byte("c")

	dst := t.TempDir()
	var out bytes.Buffer
	if err := runCp(context.Background(), "ns", []string{"demo:/logs/*.log", dst},
		cpOptions{out: &out}, fakeCpFactory(remote)); err != nil {
		t.Fatalf("runCp: %v", err)
	}
	if got := mustRead(t, filepath.Join(dst, "a.log")); got != "a" {
		t.Fatalf("a.log = %q", got)
	}
	if got := mustRead(t, filepath.Join(dst, "b.log")); got != "b" {
		t.Fatalf("b.log = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dst, "c.txt")); !os.IsNotExist(err) {
		t.Fatalf("unexpected c.txt: %v", err)
	}
	if !strings.Contains(out.String(), "/logs/a.log") || !strings.Contains(out.String(), "/logs/b.log") {
		t.Fatalf("output missing matches: %q", out.String())
	}
}

func TestCpRemoteGlobNestedAndPatterns(t *testing.T) {
	remote := newFakeRemote()
	remote.ensureDir("/data/team1")
	remote.ensureDir("/data/team2")
	remote.files["/data/team1/one.log"] = []byte("one")
	remote.files["/data/team2/two.log"] = []byte("two")
	remote.files["/data/team1/other.txt"] = []byte("other")
	remote.ensureDir("/logs")
	remote.files["/logs/a1.log"] = []byte("1")
	remote.files["/logs/a2.log"] = []byte("2")
	remote.files["/logs/a10.log"] = []byte("10")
	remote.files["/logs/b1.log"] = []byte("b")

	t.Run("nested", func(t *testing.T) {
		dst := t.TempDir()
		if err := runCp(context.Background(), "ns", []string{"demo:/data/*/*.log", dst},
			cpOptions{out: &bytes.Buffer{}}, fakeCpFactory(remote)); err != nil {
			t.Fatalf("runCp: %v", err)
		}
		if got := mustRead(t, filepath.Join(dst, "one.log")); got != "one" {
			t.Fatalf("one.log = %q", got)
		}
		if got := mustRead(t, filepath.Join(dst, "two.log")); got != "two" {
			t.Fatalf("two.log = %q", got)
		}
		if _, err := os.Stat(filepath.Join(dst, "other.txt")); !os.IsNotExist(err) {
			t.Fatalf("unexpected other.txt: %v", err)
		}
	})

	t.Run("question mark", func(t *testing.T) {
		dst := t.TempDir()
		if err := runCp(context.Background(), "ns", []string{"demo:/logs/a?.log", dst},
			cpOptions{out: &bytes.Buffer{}}, fakeCpFactory(remote)); err != nil {
			t.Fatalf("runCp: %v", err)
		}
		if got := mustRead(t, filepath.Join(dst, "a1.log")); got != "1" {
			t.Fatalf("a1.log = %q", got)
		}
		if got := mustRead(t, filepath.Join(dst, "a2.log")); got != "2" {
			t.Fatalf("a2.log = %q", got)
		}
		if _, err := os.Stat(filepath.Join(dst, "a10.log")); !os.IsNotExist(err) {
			t.Fatalf("unexpected a10.log: %v", err)
		}
	})

	t.Run("bracket", func(t *testing.T) {
		dst := t.TempDir()
		if err := runCp(context.Background(), "ns", []string{"demo:/logs/a[12].log", dst},
			cpOptions{out: &bytes.Buffer{}}, fakeCpFactory(remote)); err != nil {
			t.Fatalf("runCp: %v", err)
		}
		if got := mustRead(t, filepath.Join(dst, "a1.log")); got != "1" {
			t.Fatalf("a1.log = %q", got)
		}
		if got := mustRead(t, filepath.Join(dst, "a2.log")); got != "2" {
			t.Fatalf("a2.log = %q", got)
		}
	})
}

func TestCpRemoteGlobNoMatches(t *testing.T) {
	remote := newFakeRemote()
	remote.ensureDir("/logs")
	remote.files["/logs/a.txt"] = []byte("a")
	err := runCp(context.Background(), "ns", []string{"demo:/logs/*.log", t.TempDir()},
		cpOptions{out: &bytes.Buffer{}}, fakeCpFactory(remote))
	if err == nil || !strings.Contains(err.Error(), "no remote files match pattern") {
		t.Fatalf("expected no matches error, got %v", err)
	}
}

func TestCpRemoteGlobInvalidPattern(t *testing.T) {
	remote := newFakeRemote()
	remote.ensureDir("/logs")
	err := runCp(context.Background(), "ns", []string{"demo:/logs/[a.log", t.TempDir()},
		cpOptions{out: &bytes.Buffer{}}, fakeCpFactory(remote))
	if err == nil || !strings.Contains(err.Error(), "invalid remote glob pattern") {
		t.Fatalf("expected invalid pattern error, got %v", err)
	}
}

func TestCpRemoteGlobRemoteToRemote(t *testing.T) {
	src := newFakeRemote()
	src.ensureDir("/logs")
	src.files["/logs/a.log"] = []byte("a")
	src.files["/logs/b.log"] = []byte("b")
	dst := newFakeRemote()

	if err := runCp(context.Background(), "ns", []string{"source:/logs/*.log", "dest:/backup/"},
		cpOptions{out: &bytes.Buffer{}}, fakeNamedCpFactory(map[string]*fakeRemote{"source": src, "dest": dst})); err != nil {
		t.Fatalf("runCp: %v", err)
	}
	if string(dst.files["/backup/a.log"]) != "a" || string(dst.files["/backup/b.log"]) != "b" {
		t.Fatalf("dest files = %v", dst.files)
	}
}

func TestCpRemoteGlobRemoteToRemoteNeedsDirectory(t *testing.T) {
	src := newFakeRemote()
	src.ensureDir("/logs")
	src.files["/logs/a.log"] = []byte("a")
	src.files["/logs/b.log"] = []byte("b")
	dst := newFakeRemote()

	err := runCp(context.Background(), "ns", []string{"source:/logs/*.log", "dest:/backup/out.log"},
		cpOptions{out: &bytes.Buffer{}}, fakeNamedCpFactory(map[string]*fakeRemote{"source": src, "dest": dst}))
	if err == nil || !strings.Contains(err.Error(), "existing directory") {
		t.Fatalf("expected destination directory error, got %v", err)
	}
	if len(dst.files) != 0 {
		t.Fatalf("destination modified: %v", dst.files)
	}
}

func TestCpRemoteGlobSourceUnreachable(t *testing.T) {
	err := runCp(context.Background(), "ns", []string{"missing:/logs/*.log", t.TempDir()},
		cpOptions{out: &bytes.Buffer{}}, fakeNamedCpFactory(map[string]*fakeRemote{}))
	if err == nil || !strings.Contains(err.Error(), "source missing") {
		t.Fatalf("expected source error, got %v", err)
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

func writeSizedFile(t *testing.T, p string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, bytes.Repeat([]byte("x"), size), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestCpUploadShowsProgressForLargeFile(t *testing.T) {
	localFile := filepath.Join(t.TempDir(), "big.bin")
	writeSizedFile(t, localFile, progressThreshold+1)

	remote := newFakeRemote()
	var out, progress bytes.Buffer
	err := runCp(context.Background(), "ns", []string{localFile, "demo:/data/"},
		cpOptions{out: &out, progress: true, progressOut: &progress}, fakeCpFactory(remote))
	if err != nil {
		t.Fatalf("runCp: %v", err)
	}
	got := progress.String()
	for _, want := range []string{"Uploading", "ETA ", "/s"} {
		if !strings.Contains(got, want) {
			t.Fatalf("progress output %q missing %q", got, want)
		}
	}
	if strings.Contains(out.String(), "Uploading") {
		t.Fatalf("progress leaked into stdout output: %q", out.String())
	}
}

func TestCpUploadNoProgressForSmallFileOrDisabled(t *testing.T) {
	localFile := filepath.Join(t.TempDir(), "small.bin")
	writeSizedFile(t, localFile, progressThreshold)

	cases := []struct {
		name     string
		progress bool
	}{
		{"threshold", true},
		{"disabled", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			remote := newFakeRemote()
			var progress bytes.Buffer
			err := runCp(context.Background(), "ns", []string{localFile, "demo:/data/"},
				cpOptions{out: &bytes.Buffer{}, progress: tc.progress, progressOut: &progress}, fakeCpFactory(remote))
			if err != nil {
				t.Fatalf("runCp: %v", err)
			}
			if progress.Len() != 0 {
				t.Fatalf("expected no progress output, got %q", progress.String())
			}
		})
	}
}

func TestCpDownloadShowsProgressForLargeFile(t *testing.T) {
	remote := newFakeRemote()
	remote.ensureDir("/data")
	remote.files["/data/big.bin"] = bytes.Repeat([]byte("y"), progressThreshold+1)
	dst := t.TempDir()

	var out, progress bytes.Buffer
	err := runCp(context.Background(), "ns", []string{"demo:/data/big.bin", dst},
		cpOptions{out: &out, progress: true, progressOut: &progress}, fakeCpFactory(remote))
	if err != nil {
		t.Fatalf("runCp: %v", err)
	}
	got := progress.String()
	for _, want := range []string{"Downloading", "ETA ", "/s"} {
		if !strings.Contains(got, want) {
			t.Fatalf("progress output %q missing %q", got, want)
		}
	}
	info, err := os.Stat(filepath.Join(dst, "big.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != int64(progressThreshold+1) {
		t.Fatalf("downloaded size = %d", info.Size())
	}
}

func TestCpDownloadNoProgressForSmallFile(t *testing.T) {
	remote := newFakeRemote()
	remote.ensureDir("/data")
	remote.files["/data/small.bin"] = []byte("small")
	dst := t.TempDir()

	var progress bytes.Buffer
	err := runCp(context.Background(), "ns", []string{"demo:/data/small.bin", dst},
		cpOptions{out: &bytes.Buffer{}, progress: true, progressOut: &progress}, fakeCpFactory(remote))
	if err != nil {
		t.Fatalf("runCp: %v", err)
	}
	if progress.Len() != 0 {
		t.Fatalf("expected no progress output, got %q", progress.String())
	}
}

func TestCpRemoteToRemoteShowsProgress(t *testing.T) {
	src := newFakeRemote()
	src.ensureDir("/data")
	src.files["/data/big.bin"] = bytes.Repeat([]byte("z"), progressThreshold+1)
	dst := newFakeRemote()
	var progress bytes.Buffer
	err := runCp(context.Background(), "ns", []string{"source:/data/big.bin", "dest:/backup/"},
		cpOptions{out: &bytes.Buffer{}, progress: true, progressOut: &progress},
		fakeNamedCpFactory(map[string]*fakeRemote{"source": src, "dest": dst}))
	if err != nil {
		t.Fatalf("runCp: %v", err)
	}
	got := progress.String()
	for _, want := range []string{"Copying", "ETA ", "/s"} {
		if !strings.Contains(got, want) {
			t.Fatalf("progress output %q missing %q", got, want)
		}
	}
}

func TestCpUploadLargeProgressDisabled(t *testing.T) {
	localFile := filepath.Join(t.TempDir(), "big.bin")
	writeSizedFile(t, localFile, progressThreshold+1)
	remote := newFakeRemote()
	var progress bytes.Buffer
	err := runCp(context.Background(), "ns", []string{localFile, "demo:/data/"},
		cpOptions{out: &bytes.Buffer{}, progress: false, progressOut: &progress}, fakeCpFactory(remote))
	if err != nil {
		t.Fatalf("runCp: %v", err)
	}
	if progress.Len() != 0 {
		t.Fatalf("expected no progress when disabled, got %q", progress.String())
	}
}

func TestCpChecksumUpload(t *testing.T) {
	t.Run("verified", func(t *testing.T) {
		localFile := filepath.Join(t.TempDir(), "file.txt")
		mustWrite(t, localFile, "hello checksum")
		remote := newFakeRemote()
		var out, errOut bytes.Buffer
		err := runCp(context.Background(), "ns", []string{localFile, "demo:/data/"},
			cpOptions{out: &out, checksum: true, progressOut: &errOut}, fakeCpFactory(remote))
		if err != nil {
			t.Fatalf("runCp: %v", err)
		}
		if got := string(remote.files["/data/file.txt"]); got != "hello checksum" {
			t.Fatalf("remote content = %q", got)
		}
		if errOut.Len() != 0 {
			t.Fatalf("unexpected warning: %q", errOut.String())
		}
	})

	t.Run("mismatch", func(t *testing.T) {
		localFile := filepath.Join(t.TempDir(), "file.txt")
		mustWrite(t, localFile, "hello checksum")
		remote := newFakeRemote()
		remote.uploadHook = func(data []byte) []byte {
			cp := append([]byte(nil), data...)
			if len(cp) > 0 {
				cp[0] ^= 0xff
			}
			return cp
		}
		var out, errOut bytes.Buffer
		err := runCp(context.Background(), "ns", []string{localFile, "demo:/data/"},
			cpOptions{out: &out, checksum: true, progressOut: &errOut}, fakeCpFactory(remote))
		if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
			t.Fatalf("expected checksum mismatch, got %v", err)
		}
		if !strings.Contains(errOut.String(), "WARNING: checksum mismatch") {
			t.Fatalf("expected warning, got %q", errOut.String())
		}
	})
}

func TestCpChecksumDownload(t *testing.T) {
	t.Run("verified", func(t *testing.T) {
		remote := newFakeRemote()
		remote.ensureDir("/data")
		remote.files["/data/file.txt"] = []byte("hello checksum")
		dst := t.TempDir()
		var out, errOut bytes.Buffer
		err := runCp(context.Background(), "ns", []string{"demo:/data/file.txt", dst},
			cpOptions{out: &out, checksum: true, progressOut: &errOut}, fakeCpFactory(remote))
		if err != nil {
			t.Fatalf("runCp: %v", err)
		}
		if got := mustRead(t, filepath.Join(dst, "file.txt")); got != "hello checksum" {
			t.Fatalf("local content = %q", got)
		}
		if errOut.Len() != 0 {
			t.Fatalf("unexpected warning: %q", errOut.String())
		}
	})

	t.Run("mismatch", func(t *testing.T) {
		remote := newFakeRemote()
		remote.ensureDir("/data")
		remote.files["/data/file.txt"] = []byte("hello checksum")
		// Call 1 is the source checksum; call 2 is the transfer itself.
		remote.downloadHook = func(call int, data []byte) []byte {
			if call == 2 {
				cp := append([]byte(nil), data...)
				cp[0] ^= 0xff
				return cp
			}
			return data
		}
		dst := t.TempDir()
		var out, errOut bytes.Buffer
		err := runCp(context.Background(), "ns", []string{"demo:/data/file.txt", dst},
			cpOptions{out: &out, checksum: true, progressOut: &errOut}, fakeCpFactory(remote))
		if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
			t.Fatalf("expected checksum mismatch, got %v", err)
		}
		if !strings.Contains(errOut.String(), "WARNING: checksum mismatch") {
			t.Fatalf("expected warning, got %q", errOut.String())
		}
	})
}

func TestCpChecksumRemoteToRemote(t *testing.T) {
	t.Run("verified", func(t *testing.T) {
		src := newFakeRemote()
		src.files["/data/a.txt"] = []byte("payload")
		dst := newFakeRemote()
		var out, errOut bytes.Buffer
		err := runCp(context.Background(), "ns", []string{"source:/data/a.txt", "dest:/backup/"},
			cpOptions{out: &out, checksum: true, progressOut: &errOut},
			fakeNamedCpFactory(map[string]*fakeRemote{"source": src, "dest": dst}))
		if err != nil {
			t.Fatalf("runCp: %v", err)
		}
		if got := string(dst.files["/backup/a.txt"]); got != "payload" {
			t.Fatalf("dest content = %q", got)
		}
		if errOut.Len() != 0 {
			t.Fatalf("unexpected warning: %q", errOut.String())
		}
	})

	t.Run("mismatch", func(t *testing.T) {
		src := newFakeRemote()
		src.files["/data/a.txt"] = []byte("payload")
		dst := newFakeRemote()
		dst.uploadHook = func(data []byte) []byte {
			cp := append([]byte(nil), data...)
			cp[0] ^= 0xff
			return cp
		}
		var out, errOut bytes.Buffer
		err := runCp(context.Background(), "ns", []string{"source:/data/a.txt", "dest:/backup/"},
			cpOptions{out: &out, checksum: true, progressOut: &errOut},
			fakeNamedCpFactory(map[string]*fakeRemote{"source": src, "dest": dst}))
		if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
			t.Fatalf("expected checksum mismatch, got %v", err)
		}
		if !strings.Contains(errOut.String(), "WARNING: checksum mismatch") {
			t.Fatalf("expected warning, got %q", errOut.String())
		}
	})
}

func TestCpChecksumDirectories(t *testing.T) {
	t.Run("upload", func(t *testing.T) {
		src := t.TempDir()
		mustWrite(t, filepath.Join(src, "a.txt"), "alpha")
		mustWrite(t, filepath.Join(src, "sub", "b.txt"), "beta")
		remote := newFakeRemote()
		var out, errOut bytes.Buffer
		err := runCp(context.Background(), "ns", []string{src, "demo:/data/"},
			cpOptions{recursive: true, checksum: true, out: &out, progressOut: &errOut}, fakeCpFactory(remote))
		if err != nil {
			t.Fatalf("runCp: %v", err)
		}
		if errOut.Len() != 0 {
			t.Fatalf("unexpected warning: %q", errOut.String())
		}
	})

	t.Run("download", func(t *testing.T) {
		remote := newFakeRemote()
		remote.ensureDir("/data/logs/sub")
		remote.files["/data/logs/a.txt"] = []byte("alpha")
		remote.files["/data/logs/sub/b.txt"] = []byte("beta")
		dst := filepath.Join(t.TempDir(), "logs")
		var out, errOut bytes.Buffer
		err := runCp(context.Background(), "ns", []string{"demo:/data/logs", dst},
			cpOptions{recursive: true, checksum: true, out: &out, progressOut: &errOut}, fakeCpFactory(remote))
		if err != nil {
			t.Fatalf("runCp: %v", err)
		}
		if got := mustRead(t, filepath.Join(dst, "sub", "b.txt")); got != "beta" {
			t.Fatalf("local content = %q", got)
		}
		if errOut.Len() != 0 {
			t.Fatalf("unexpected warning: %q", errOut.String())
		}
	})
}

func updateMaxAtomic(max *atomic.Int32, n int32) {
	for {
		old := max.Load()
		if n <= old || max.CompareAndSwap(old, n) {
			return
		}
	}
}

func TestNewCpCmdConcurrencyFlag(t *testing.T) {
	cmd := NewCpCmd(func() (*client.K8sClient, error) {
		t.Fatal("getK8s should not be called for flag check")
		return nil, nil
	})
	f := cmd.Flags().Lookup("concurrency")
	if f == nil {
		t.Fatal("expected --concurrency flag")
	}
	if f.DefValue != "4" {
		t.Fatalf("expected default concurrency 4, got %q", f.DefValue)
	}
	if f.Shorthand != "j" {
		t.Fatalf("expected -j shorthand, got %q", f.Shorthand)
	}
}

func TestCpRejectsInvalidConcurrency(t *testing.T) {
	for _, flag := range []string{"--concurrency=0", "--concurrency=-1"} {
		cmd := NewCpCmd(func() (*client.K8sClient, error) {
			t.Fatal("getK8s should not be called with invalid concurrency")
			return nil, nil
		})
		cmd.SilenceErrors = true
		cmd.SilenceUsage = true
		cmd.SetArgs([]string{"a", "b", flag})
		if err := cmd.Execute(); err == nil {
			t.Fatalf("expected error for %s", flag)
		}
	}
}

func TestCpUploadMultipleSourcesConcurrentWithProgress(t *testing.T) {
	dir := t.TempDir()
	f1 := filepath.Join(dir, "file-a.bin")
	f2 := filepath.Join(dir, "file-b.bin")
	writeSizedFile(t, f1, progressThreshold+1)
	writeSizedFile(t, f2, progressThreshold+1)

	remote := newFakeRemote()
	var inFlight, maxInFlight atomic.Int32
	started := make(chan struct{})
	var once sync.Once
	remote.uploadHook = func(data []byte) []byte {
		n := inFlight.Add(1)
		updateMaxAtomic(&maxInFlight, n)
		if n == 2 {
			once.Do(func() { close(started) })
		}
		select {
		case <-started:
		case <-time.After(2 * time.Second):
		}
		inFlight.Add(-1)
		return data
	}

	var out, progress bytes.Buffer
	err := runCp(context.Background(), "ns", []string{f1, f2, "demo:/data/"},
		cpOptions{out: &out, progress: true, progressOut: &progress, concurrency: 2}, fakeCpFactory(remote))
	if err != nil {
		t.Fatalf("runCp: %v", err)
	}
	if maxInFlight.Load() < 2 {
		t.Fatalf("expected parallel uploads, max in flight = %d", maxInFlight.Load())
	}
	if strings.Count(out.String(), "Uploaded ") != 2 {
		t.Fatalf("expected two upload messages, got %q", out.String())
	}
	gotProgress := progress.String()
	for _, want := range []string{"Uploading file-a.bin", "Uploading file-b.bin", "ETA "} {
		if !strings.Contains(gotProgress, want) {
			t.Fatalf("progress output %q missing %q", gotProgress, want)
		}
	}
	if len(remote.files["/data/file-a.bin"]) != progressThreshold+1 ||
		len(remote.files["/data/file-b.bin"]) != progressThreshold+1 {
		t.Fatalf("unexpected remote files sizes a=%d b=%d",
			len(remote.files["/data/file-a.bin"]), len(remote.files["/data/file-b.bin"]))
	}
}

func TestCpDownloadMultipleSourcesConcurrentWithProgress(t *testing.T) {
	remote := newFakeRemote()
	remote.ensureDir("/data")
	big := bytes.Repeat([]byte("y"), progressThreshold+1)
	remote.files["/data/a.bin"] = big
	remote.files["/data/b.bin"] = append([]byte(nil), big...)

	var inFlight, maxInFlight atomic.Int32
	started := make(chan struct{})
	var once sync.Once
	remote.downloadHook = func(_ int, data []byte) []byte {
		n := inFlight.Add(1)
		updateMaxAtomic(&maxInFlight, n)
		if n == 2 {
			once.Do(func() { close(started) })
		}
		select {
		case <-started:
		case <-time.After(2 * time.Second):
		}
		inFlight.Add(-1)
		return data
	}

	dst := t.TempDir()
	var out, progress bytes.Buffer
	err := runCp(context.Background(), "ns", []string{"demo:/data/a.bin", "demo:/data/b.bin", dst},
		cpOptions{out: &out, progress: true, progressOut: &progress, concurrency: 2}, fakeCpFactory(remote))
	if err != nil {
		t.Fatalf("runCp: %v", err)
	}
	if maxInFlight.Load() < 2 {
		t.Fatalf("expected parallel downloads, max in flight = %d", maxInFlight.Load())
	}
	for _, name := range []string{"a.bin", "b.bin"} {
		info, err := os.Stat(filepath.Join(dst, name))
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() != int64(progressThreshold+1) {
			t.Fatalf("%s size = %d", name, info.Size())
		}
	}
	gotProgress := progress.String()
	for _, want := range []string{"Downloading a.bin", "Downloading b.bin", "ETA "} {
		if !strings.Contains(gotProgress, want) {
			t.Fatalf("progress output %q missing %q", gotProgress, want)
		}
	}
}

func TestCpRemoteToRemoteMultipleSourcesConcurrent(t *testing.T) {
	src := newFakeRemote()
	src.files["/data/a.txt"] = []byte("alpha")
	src.files["/data/b.txt"] = []byte("beta")

	dst := newFakeRemote()
	var inFlight, maxInFlight atomic.Int32
	started := make(chan struct{})
	var once sync.Once
	dst.uploadHook = func(data []byte) []byte {
		n := inFlight.Add(1)
		updateMaxAtomic(&maxInFlight, n)
		if n == 2 {
			once.Do(func() { close(started) })
		}
		select {
		case <-started:
		case <-time.After(2 * time.Second):
		}
		inFlight.Add(-1)
		return data
	}

	err := runCp(context.Background(), "ns", []string{"source:/data/a.txt", "source:/data/b.txt", "dest:/backup/"},
		cpOptions{out: &bytes.Buffer{}, concurrency: 2},
		fakeNamedCpFactory(map[string]*fakeRemote{"source": src, "dest": dst}))
	if err != nil {
		t.Fatalf("runCp: %v", err)
	}
	if maxInFlight.Load() < 2 {
		t.Fatalf("expected parallel copies, max in flight = %d", maxInFlight.Load())
	}
	if string(dst.files["/backup/a.txt"]) != "alpha" || string(dst.files["/backup/b.txt"]) != "beta" {
		t.Fatalf("dest files = %v", dst.files)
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
