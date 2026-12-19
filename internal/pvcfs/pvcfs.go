package pvcfs

import (
	"context"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/hanwen/go-fuse/v2/fuse/nodefs"
	"github.com/hanwen/go-fuse/v2/fuse/pathfs"
	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
)

// fileAgent is the subset of the agent client used by the FUSE filesystem.
type fileAgent interface {
	ListFiles(ctx context.Context, p string) (*client.ListResponse, error)
	DownloadFile(ctx context.Context, p string) ([]byte, string, error)
	WriteFile(ctx context.Context, p string, data []byte) error
	Mkdir(ctx context.Context, p string) error
	RemovePath(ctx context.Context, p string) error
	RenamePath(ctx context.Context, from, to string) error
}

type PvcFs struct {
	pathfs.FileSystem
	client   fileAgent
	readonly bool
	timeout  time.Duration
}

func New(c *client.AgentClient, readonly bool, timeout time.Duration) *PvcFs {
	if any(c) == nil {
		return newWithAgent(nil, readonly, timeout)
	}
	return newWithAgent(c, readonly, timeout)
}

func newWithAgent(agent fileAgent, readonly bool, timeout time.Duration) *PvcFs {
	return &PvcFs{
		FileSystem: pathfs.NewDefaultFileSystem(),
		client:     agent,
		readonly:   readonly,
		timeout:    timeout,
	}
}

func (fs *PvcFs) callContext() (context.Context, context.CancelFunc) {
	if fs.timeout <= 0 {
		return context.Background(), func() {}
	}
	return context.WithTimeout(context.Background(), fs.timeout)
}

func (fs *PvcFs) String() string {
	return "pvcfs"
}

func (fs *PvcFs) fileMode(isDir bool) uint32 {
	if isDir {
		if fs.readonly {
			return fuse.S_IFDIR | 0555
		}
		return fuse.S_IFDIR | 0755
	}
	if fs.readonly {
		return fuse.S_IFREG | 0444
	}
	return fuse.S_IFREG | 0644
}

func agentPathFor(name string) string {
	if name == "" || name == "." {
		return "/"
	}
	return "/" + strings.TrimPrefix(name, "/")
}

func (fs *PvcFs) GetAttr(name string, ctx *fuse.Context) (*fuse.Attr, fuse.Status) {
	if name == "" {
		return &fuse.Attr{
			Mode:  fs.fileMode(true),
			Owner: *fuse.CurrentOwner(),
		}, fuse.OK
	}

	parentDir, baseName := path.Dir(name), path.Base(name)
	if parentDir == "." {
		parentDir = ""
	}

	entries, err := fs.listFiles("/" + parentDir)
	if err != nil {
		return nil, fuse.ENOENT
	}

	for _, entry := range entries.Entries {
		if entry.Name == baseName {
			modTime := time.Now()
			if t, err := time.Parse("2006-01-02T15:04:05Z07:00", entry.ModTime); err == nil {
				modTime = t
			}
			return &fuse.Attr{
				Mode:  fs.fileMode(entry.IsDir),
				Size:  uint64(entry.Size),
				Mtime: uint64(modTime.Unix()),
				Owner: *fuse.CurrentOwner(),
			}, fuse.OK
		}
	}

	return nil, fuse.ENOENT
}

func (fs *PvcFs) OpenDir(name string, ctx *fuse.Context) ([]fuse.DirEntry, fuse.Status) {
	entries, err := fs.listFiles(agentPathFor(name))
	if err != nil {
		return nil, fuse.ENOENT
	}

	result := make([]fuse.DirEntry, 0, len(entries.Entries))
	for _, e := range entries.Entries {
		mode := fuse.S_IFREG
		if e.IsDir {
			mode = fuse.S_IFDIR
		}
		result = append(result, fuse.DirEntry{
			Name: e.Name,
			Mode: uint32(mode),
		})
	}
	return result, fuse.OK
}

func (fs *PvcFs) listFiles(agentPath string) (*client.ListResponse, error) {
	ctx, cancel := fs.callContext()
	defer cancel()
	return fs.client.ListFiles(ctx, agentPath)
}

func (fs *PvcFs) Open(name string, flags uint32, ctx *fuse.Context) (nodefs.File, fuse.Status) {
	if flags&fuse.O_ANYWRITE != 0 && fs.readonly {
		return nil, fuse.EROFS
	}
	return &pvcFile{
		fs:       fs,
		path:     agentPathFor(name),
		writable: flags&fuse.O_ANYWRITE != 0,
		created:  false,
	}, fuse.OK
}

func (fs *PvcFs) Create(name string, flags uint32, mode uint32, ctx *fuse.Context) (nodefs.File, fuse.Status) {
	if fs.readonly {
		return nil, fuse.EROFS
	}
	p := agentPathFor(name)
	f := &pvcFile{
		fs:       fs,
		path:     p,
		writable: true,
		created:  true,
		loaded:   true,
	}
	if err := f.persist(); err != nil {
		return nil, fuse.EIO
	}
	return f, fuse.OK
}

func (fs *PvcFs) mkdirError(err error) fuse.Status {
	if err != nil {
		return fuse.EIO
	}
	return fuse.OK
}

func (fs *PvcFs) Mkdir(name string, mode uint32, ctx *fuse.Context) fuse.Status {
	if fs.readonly {
		return fuse.EROFS
	}
	ctx2, cancel := fs.callContext()
	defer cancel()
	return fs.mkdirError(fs.client.Mkdir(ctx2, agentPathFor(name)))
}

func (fs *PvcFs) Rmdir(name string, ctx *fuse.Context) fuse.Status {
	return fs.remove(name)
}

func (fs *PvcFs) Unlink(name string, ctx *fuse.Context) fuse.Status {
	return fs.remove(name)
}

func (fs *PvcFs) remove(name string) fuse.Status {
	if fs.readonly {
		return fuse.EROFS
	}
	p := agentPathFor(name)
	if p == "/" {
		return fuse.EPERM
	}
	ctx, cancel := fs.callContext()
	defer cancel()
	return fs.mkdirError(fs.client.RemovePath(ctx, p))
}

func (fs *PvcFs) Rename(oldName, newName string, ctx *fuse.Context) fuse.Status {
	if fs.readonly {
		return fuse.EROFS
	}
	ctx2, cancel := fs.callContext()
	defer cancel()
	return fs.mkdirError(fs.client.RenamePath(ctx2, agentPathFor(oldName), agentPathFor(newName)))
}

func (fs *PvcFs) Truncate(name string, size uint64, ctx *fuse.Context) fuse.Status {
	if fs.readonly {
		return fuse.EROFS
	}
	ctx2, cancel := fs.callContext()
	defer cancel()
	p := agentPathFor(name)
	var (
		data []byte
		err  error
	)
	if size > 0 {
		data, _, err = fs.client.DownloadFile(ctx2, p)
		if err != nil {
			return fuse.EIO
		}
	}
	if uint64(len(data)) > size {
		data = data[:size]
	} else if uint64(len(data)) < size {
		grown := make([]byte, size)
		copy(grown, data)
		data = grown
	}
	if err := fs.client.WriteFile(ctx2, p, data); err != nil {
		return fuse.EIO
	}
	return fuse.OK
}

func (fs *PvcFs) Chmod(name string, mode uint32, ctx *fuse.Context) fuse.Status {
	if fs.readonly {
		return fuse.EROFS
	}
	return fuse.ENOSYS
}

func (fs *PvcFs) Chown(name string, uid uint32, gid uint32, ctx *fuse.Context) fuse.Status {
	if fs.readonly {
		return fuse.EROFS
	}
	return fuse.ENOSYS
}

type pvcFile struct {
	fs   *PvcFs
	path string

	writable bool
	created  bool

	once   sync.Once
	loaded bool
	mu     sync.Mutex
	data   []byte
	err    error
}

func (f *pvcFile) SetInode(*nodefs.Inode) {}
func (f *pvcFile) InnerFile() nodefs.File { return nil }
func (f *pvcFile) String() string         { return "pvcFile:" + f.path }

func (f *pvcFile) load() {
	f.once.Do(func() {
		if f.loaded {
			return
		}
		ctx, cancel := f.fs.callContext()
		defer cancel()
		f.data, _, f.err = f.fs.client.DownloadFile(ctx, f.path)
		if f.err == nil {
			f.loaded = true
		}
	})
}

func (f *pvcFile) Read(dest []byte, off int64) (fuse.ReadResult, fuse.Status) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.load()
	if f.err != nil {
		return nil, fuse.EIO
	}

	if int(off) >= len(f.data) {
		return fuse.ReadResultData(nil), fuse.OK
	}
	end := int(off) + len(dest)
	if end > len(f.data) {
		end = len(f.data)
	}
	return fuse.ReadResultData(f.data[off:end]), fuse.OK
}

func (f *pvcFile) persist() error {
	ctx, cancel := f.fs.callContext()
	defer cancel()
	return f.fs.client.WriteFile(ctx, f.path, f.data)
}

func (f *pvcFile) Write(data []byte, off int64) (uint32, fuse.Status) {
	if f.fs.readonly {
		return 0, fuse.EROFS
	}
	if !f.writable {
		return 0, fuse.EBADF
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.load()
	if f.err != nil {
		return 0, fuse.EIO
	}

	end := int(off) + len(data)
	if end > len(f.data) {
		grown := make([]byte, end)
		copy(grown, f.data)
		f.data = grown
	}
	copy(f.data[off:], data)
	if err := f.persist(); err != nil {
		return 0, fuse.EIO
	}
	return uint32(len(data)), fuse.OK
}

func (f *pvcFile) Truncate(size uint64) fuse.Status {
	if f.fs.readonly {
		return fuse.EROFS
	}
	if !f.writable {
		return fuse.EBADF
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.load()
	if f.err != nil {
		return fuse.EIO
	}
	if uint64(len(f.data)) > size {
		f.data = f.data[:size]
	} else if uint64(len(f.data)) < size {
		grown := make([]byte, size)
		copy(grown, f.data)
		f.data = grown
	}
	if err := f.persist(); err != nil {
		return fuse.EIO
	}
	return fuse.OK
}

func (f *pvcFile) Flush() fuse.Status {
	if f.fs.readonly && f.writable {
		return fuse.EROFS
	}
	return fuse.OK
}

func (f *pvcFile) Release() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.data = nil
}

func (f *pvcFile) Fsync(flags int) fuse.Status {
	if f.fs.readonly && f.writable {
		return fuse.EROFS
	}
	return fuse.OK
}

func (f *pvcFile) GetAttr(out *fuse.Attr) fuse.Status { return fuse.ENOSYS }
func (f *pvcFile) Chown(uid uint32, gid uint32) fuse.Status {
	return fuse.ENOSYS
}
func (f *pvcFile) Chmod(perms uint32) fuse.Status { return fuse.ENOSYS }
func (f *pvcFile) Utimens(atime *time.Time, mtime *time.Time) fuse.Status {
	return fuse.ENOSYS
}
func (f *pvcFile) Allocate(off uint64, size uint64, mode uint32) fuse.Status {
	return fuse.ENOSYS
}
func (f *pvcFile) GetLk(owner uint64, lk *fuse.FileLock, flags uint32, out *fuse.FileLock) fuse.Status {
	return fuse.ENOSYS
}
func (f *pvcFile) SetLk(owner uint64, lk *fuse.FileLock, flags uint32) fuse.Status {
	return fuse.ENOSYS
}
func (f *pvcFile) SetLkw(owner uint64, lk *fuse.FileLock, flags uint32) fuse.Status {
	return fuse.ENOSYS
}
