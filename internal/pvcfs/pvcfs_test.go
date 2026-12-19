package pvcfs

import (
	"context"
	"errors"
	"path"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
)

type fakeAgent struct {
	mu          sync.Mutex
	files       map[string][]byte
	dirs        map[string]bool
	listErr     error
	downloadErr error
	writeErr    error
	mkdirErr    error
	removeErr   error
	renameErr   error
	writes      []string
	mkdirs      []string
	removes     []string
	renames     [][2]string
}

func newFakeAgent() *fakeAgent {
	return &fakeAgent{
		files: map[string][]byte{"/existing.txt": []byte("hello")},
		dirs:  map[string]bool{"/": true, "/dir": true},
	}
}

func (a *fakeAgent) ListFiles(_ context.Context, p string) (*client.ListResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.listErr != nil {
		return nil, a.listErr
	}
	resp := &client.ListResponse{Path: p}
	for name, data := range a.files {
		if path.Dir(name) == p {
			resp.Entries = append(resp.Entries, client.FileEntry{
				Name:    path.Base(name),
				Size:    int64(len(data)),
				ModTime: time.Now().Format(time.RFC3339),
			})
		}
	}
	for dir := range a.dirs {
		if dir != "/" && path.Dir(dir) == p {
			resp.Entries = append(resp.Entries, client.FileEntry{
				Name:    path.Base(dir),
				IsDir:   true,
				ModTime: time.Now().Format(time.RFC3339),
			})
		}
	}
	return resp, nil
}

func (a *fakeAgent) DownloadFile(_ context.Context, p string) ([]byte, string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.downloadErr != nil {
		return nil, "", a.downloadErr
	}
	data, ok := a.files[p]
	if !ok {
		return nil, "", errors.New("not found")
	}
	return append([]byte(nil), data...), "", nil
}

func (a *fakeAgent) WriteFile(_ context.Context, p string, data []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.writeErr != nil {
		return a.writeErr
	}
	a.writes = append(a.writes, p)
	a.files[p] = append([]byte(nil), data...)
	return nil
}

func (a *fakeAgent) Mkdir(_ context.Context, p string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.mkdirErr != nil {
		return a.mkdirErr
	}
	a.mkdirs = append(a.mkdirs, p)
	a.dirs[p] = true
	return nil
}

func (a *fakeAgent) RemovePath(_ context.Context, p string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.removeErr != nil {
		return a.removeErr
	}
	a.removes = append(a.removes, p)
	delete(a.files, p)
	delete(a.dirs, p)
	return nil
}

func (a *fakeAgent) RenamePath(_ context.Context, from, to string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.renameErr != nil {
		return a.renameErr
	}
	a.renames = append(a.renames, [2]string{from, to})
	data, ok := a.files[from]
	if !ok {
		return errors.New("not found")
	}
	delete(a.files, from)
	a.files[to] = data
	return nil
}

func TestWritePersistsAndReadsBack(t *testing.T) {
	agent := newFakeAgent()
	fs := newWithAgent(agent, false, time.Second)
	f, status := fs.Open("existing.txt", syscall.O_RDWR, nil)
	if status != fuse.OK {
		t.Fatalf("open status = %v", status)
	}
	n, status := f.Write([]byte(" world"), 5)
	if status != fuse.OK || n != 6 {
		t.Fatalf("write = %d, %v", n, status)
	}
	if got := string(agent.files["/existing.txt"]); got != "hello world" {
		t.Fatalf("agent content = %q", got)
	}
	res, status := f.Read(make([]byte, 20), 0)
	if status != fuse.OK {
		t.Fatalf("read status = %v", status)
	}
	data, _ := res.Bytes(nil)
	if string(data) != "hello world" {
		t.Fatalf("read = %q", data)
	}
}

func TestWriteAtOffsetExtendsWithZeros(t *testing.T) {
	agent := newFakeAgent()
	fs := newWithAgent(agent, false, 0)
	f, status := fs.Create("new.bin", syscall.O_RDWR|syscall.O_CREAT, 0644, nil)
	if status != fuse.OK {
		t.Fatalf("create status = %v", status)
	}
	n, status := f.Write([]byte("ab"), 2)
	if status != fuse.OK || n != 2 {
		t.Fatalf("write = %d, %v", n, status)
	}
	if got := agent.files["/new.bin"]; len(got) != 4 || got[0] != 0 || got[1] != 0 || got[2] != 'a' || got[3] != 'b' {
		t.Fatalf("agent content = %v", got)
	}
}

func TestCreateTruncatesAndCreatesFile(t *testing.T) {
	agent := newFakeAgent()
	fs := newWithAgent(agent, false, 0)
	f, status := fs.Create("created.txt", 0, 0644, nil)
	if status != fuse.OK {
		t.Fatalf("create status = %v", status)
	}
	if data, ok := agent.files["/created.txt"]; !ok || len(data) != 0 {
		t.Fatalf("created file = %q, ok=%v", data, ok)
	}
	if _, status := f.Write([]byte("data"), 0); status != fuse.OK {
		t.Fatalf("write status = %v", status)
	}
	if got := string(agent.files["/created.txt"]); got != "data" {
		t.Fatalf("content = %q", got)
	}
}

func TestMkdirRemoveRename(t *testing.T) {
	agent := newFakeAgent()
	fs := newWithAgent(agent, false, 0)
	if status := fs.Mkdir("newdir", 0755, nil); status != fuse.OK {
		t.Fatalf("mkdir status = %v", status)
	}
	if len(agent.mkdirs) != 1 || agent.mkdirs[0] != "/newdir" {
		t.Fatalf("mkdirs = %v", agent.mkdirs)
	}
	if status := fs.Rename("existing.txt", "renamed.txt", nil); status != fuse.OK {
		t.Fatalf("rename status = %v", status)
	}
	if _, ok := agent.files["/renamed.txt"]; !ok {
		t.Fatal("renamed file missing on agent")
	}
	if status := fs.Unlink("renamed.txt", nil); status != fuse.OK {
		t.Fatalf("unlink status = %v", status)
	}
	if _, ok := agent.files["/renamed.txt"]; ok {
		t.Fatal("unlinked file still present")
	}
	if status := fs.Rmdir("dir", nil); status != fuse.OK {
		t.Fatalf("rmdir status = %v", status)
	}
	if status := fs.Unlink("", nil); status != fuse.EPERM {
		t.Fatalf("root unlink status = %v, want EPERM", status)
	}
}

func TestTruncate(t *testing.T) {
	agent := newFakeAgent()
	fs := newWithAgent(agent, false, 0)
	if status := fs.Truncate("existing.txt", 2, nil); status != fuse.OK {
		t.Fatalf("truncate shrink status = %v", status)
	}
	if got := string(agent.files["/existing.txt"]); got != "he" {
		t.Fatalf("shrink content = %q", got)
	}
	if status := fs.Truncate("existing.txt", 4, nil); status != fuse.OK {
		t.Fatalf("truncate grow status = %v", status)
	}
	got := agent.files["/existing.txt"]
	if len(got) != 4 || got[0] != 'h' || got[1] != 'e' || got[2] != 0 || got[3] != 0 {
		t.Fatalf("grow content = %v", got)
	}
}

func TestReadOnlyReturnsEROFS(t *testing.T) {
	agent := newFakeAgent()
	fs := newWithAgent(agent, true, 0)
	if _, status := fs.Open("existing.txt", syscall.O_RDWR, nil); status != fuse.EROFS {
		t.Fatalf("open rw status = %v", status)
	}
	if _, status := fs.Create("new.txt", 0, 0644, nil); status != fuse.EROFS {
		t.Fatalf("create status = %v", status)
	}
	if status := fs.Mkdir("d", 0755, nil); status != fuse.EROFS {
		t.Fatalf("mkdir status = %v", status)
	}
	if status := fs.Unlink("existing.txt", nil); status != fuse.EROFS {
		t.Fatalf("unlink status = %v", status)
	}
	if status := fs.Rmdir("dir", nil); status != fuse.EROFS {
		t.Fatalf("rmdir status = %v", status)
	}
	if status := fs.Rename("existing.txt", "x", nil); status != fuse.EROFS {
		t.Fatalf("rename status = %v", status)
	}
	if status := fs.Truncate("existing.txt", 0, nil); status != fuse.EROFS {
		t.Fatalf("truncate status = %v", status)
	}

	f, status := fs.Open("existing.txt", syscall.O_RDONLY, nil)
	if status != fuse.OK {
		t.Fatalf("open ro status = %v", status)
	}
	if _, status := f.Write([]byte("x"), 0); status != fuse.EROFS {
		t.Fatalf("write status = %v", status)
	}
	if status := f.Truncate(0); status != fuse.EROFS {
		t.Fatalf("file truncate status = %v", status)
	}
}

func TestAgentErrorsMapToEIO(t *testing.T) {
	agent := newFakeAgent()
	agent.writeErr = errors.New("boom")
	agent.mkdirErr = errors.New("boom")
	agent.removeErr = errors.New("boom")
	agent.renameErr = errors.New("boom")
	fs := newWithAgent(agent, false, 0)
	if _, status := fs.Create("new.txt", 0, 0644, nil); status != fuse.EIO {
		t.Fatalf("create err status = %v", status)
	}
	if status := fs.Mkdir("d", 0755, nil); status != fuse.EIO {
		t.Fatalf("mkdir err status = %v", status)
	}
	if status := fs.Unlink("existing.txt", nil); status != fuse.EIO {
		t.Fatalf("unlink err status = %v", status)
	}
	if status := fs.Rename("existing.txt", "y", nil); status != fuse.EIO {
		t.Fatalf("rename err status = %v", status)
	}

	f := &pvcFile{fs: fs, path: "/existing.txt", writable: true, loaded: true, data: []byte("x")}
	if _, status := f.Write([]byte("y"), 0); status != fuse.EIO {
		t.Fatalf("write err status = %v", status)
	}
}

func TestGetAttrAndOpenDir(t *testing.T) {
	agent := newFakeAgent()
	fs := newWithAgent(agent, false, 0)
	if status := fs.Mkdir("sub", 0755, nil); status != fuse.OK {
		t.Fatalf("mkdir status = %v", status)
	}
	attr, status := fs.GetAttr("existing.txt", nil)
	if status != fuse.OK || attr.Size != 5 || attr.Mode&fuse.S_IFREG == 0 {
		t.Fatalf("attr = %+v, status = %v", attr, status)
	}
	attr, status = fs.GetAttr("dir", nil)
	if status != fuse.OK || attr.Mode&fuse.S_IFDIR == 0 {
		t.Fatalf("dir attr = %+v, status = %v", attr, status)
	}
	if _, status := fs.GetAttr("missing", nil); status != fuse.ENOENT {
		t.Fatalf("missing attr status = %v", status)
	}
	entries, status := fs.OpenDir("", nil)
	if status != fuse.OK {
		t.Fatalf("open root status = %v", status)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name)
	}
	if !strings.Contains(strings.Join(names, ","), "existing.txt") {
		t.Fatalf("root entries = %v", names)
	}
}
