package pvcfs

import (
	"context"
	"path"
	"sync"
	"time"

	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/hanwen/go-fuse/v2/fuse/nodefs"
	"github.com/hanwen/go-fuse/v2/fuse/pathfs"
	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
)

type PvcFs struct {
	pathfs.FileSystem
	client   *client.AgentClient
	readonly bool
	timeout  time.Duration
}

func New(client *client.AgentClient, readonly bool, timeout time.Duration) *PvcFs {
	return &PvcFs{
		FileSystem: pathfs.NewDefaultFileSystem(),
		client:     client,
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

func (fs *PvcFs) GetAttr(name string, ctx *fuse.Context) (*fuse.Attr, fuse.Status) {
	if name == "" {
		return &fuse.Attr{
			Mode:  fuse.S_IFDIR | 0555,
			Owner: *fuse.CurrentOwner(),
		}, fuse.OK
	}

	parentDir, baseName := path.Dir(name), path.Base(name)

	agentPath := "/" + parentDir
	if parentDir == "." {
		agentPath = "/"
	}

	entries, err := fs.listFiles(agentPath)
	if err != nil {
		return nil, fuse.ENOENT
	}

	for _, entry := range entries.Entries {
		if entry.Name == baseName {
			mode := fuse.S_IFREG | 0444
			if entry.IsDir {
				mode = fuse.S_IFDIR | 0555
			}
			modTime := time.Now()
			if t, err := time.Parse("2006-01-02T15:04:05Z07:00", entry.ModTime); err == nil {
				modTime = t
			}
			return &fuse.Attr{
				Mode:  uint32(mode),
				Size:  uint64(entry.Size),
				Mtime: uint64(modTime.Unix()),
				Owner: *fuse.CurrentOwner(),
			}, fuse.OK
		}
	}

	return nil, fuse.ENOENT
}

func (fs *PvcFs) OpenDir(name string, ctx *fuse.Context) ([]fuse.DirEntry, fuse.Status) {
	agentPath := "/" + name
	if name == "" {
		agentPath = "/"
	}

	entries, err := fs.listFiles(agentPath)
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
		fs:   fs,
		path: "/" + name,
	}, fuse.OK
}

func (fs *PvcFs) Create(name string, flags uint32, mode uint32, ctx *fuse.Context) (nodefs.File, fuse.Status) {
	if fs.readonly {
		return nil, fuse.EROFS
	}
	return &pvcFile{
		fs:   fs,
		path: "/" + name,
	}, fuse.OK
}

type pvcFile struct {
	fs   *PvcFs
	path string

	once sync.Once
	data []byte
	err  error
}

func (f *pvcFile) SetInode(*nodefs.Inode) {}
func (f *pvcFile) InnerFile() nodefs.File { return nil }
func (f *pvcFile) String() string         { return "pvcFile:" + f.path }

func (f *pvcFile) Read(dest []byte, off int64) (fuse.ReadResult, fuse.Status) {
	f.once.Do(func() {
		ctx, cancel := f.fs.callContext()
		defer cancel()
		f.data, _, f.err = f.fs.client.DownloadFile(ctx, f.path)
	})
	if f.err != nil {
		return nil, fuse.EIO
	}

	end := int(off) + len(dest)
	if end > len(f.data) {
		end = len(f.data)
	}
	if int(off) >= len(f.data) {
		return fuse.ReadResultData(nil), fuse.OK
	}

	return fuse.ReadResultData(f.data[off:end]), fuse.OK
}

func (f *pvcFile) Write(data []byte, off int64) (uint32, fuse.Status) {
	if f.fs.readonly {
		return 0, fuse.EROFS
	}
	return 0, fuse.ENOSYS
}

func (f *pvcFile) Truncate(size uint64) fuse.Status {
	if f.fs.readonly {
		return fuse.EROFS
	}
	return fuse.ENOSYS
}

func (f *pvcFile) Flush() fuse.Status                                        { return fuse.OK }
func (f *pvcFile) Release()                                                  { f.data = nil }
func (f *pvcFile) Fsync(flags int) fuse.Status                               { return fuse.OK }
func (f *pvcFile) GetAttr(out *fuse.Attr) fuse.Status                        { return fuse.ENOSYS }
func (f *pvcFile) Chown(uid uint32, gid uint32) fuse.Status                  { return fuse.ENOSYS }
func (f *pvcFile) Chmod(perms uint32) fuse.Status                            { return fuse.ENOSYS }
func (f *pvcFile) Utimens(atime *time.Time, mtime *time.Time) fuse.Status    { return fuse.ENOSYS }
func (f *pvcFile) Allocate(off uint64, size uint64, mode uint32) fuse.Status { return fuse.ENOSYS }
func (f *pvcFile) GetLk(owner uint64, lk *fuse.FileLock, flags uint32, out *fuse.FileLock) fuse.Status {
	return fuse.ENOSYS
}
func (f *pvcFile) SetLk(owner uint64, lk *fuse.FileLock, flags uint32) fuse.Status {
	return fuse.ENOSYS
}
func (f *pvcFile) SetLkw(owner uint64, lk *fuse.FileLock, flags uint32) fuse.Status {
	return fuse.ENOSYS
}
