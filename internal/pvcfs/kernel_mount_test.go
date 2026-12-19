package pvcfs

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/hanwen/go-fuse/v2/fuse/nodefs"
	"github.com/hanwen/go-fuse/v2/fuse/pathfs"
)

// kernelFUSEAvailable reports whether the host appears to have a usable FUSE
// kernel implementation. Standard CI runners do not ship /dev/fuse or macFUSE,
// so tests depending on a real mount must skip instead of failing.
func kernelFUSEAvailable() bool {
	switch runtime.GOOS {
	case "darwin":
		for _, p := range []string{"/Library/Filesystems/macfuse.fs", "/Library/Filesystems/fuse-t.fs"} {
			if _, err := os.Stat(p); err == nil {
				return true
			}
		}
		return false
	case "linux":
		if _, err := os.Stat("/dev/fuse"); err != nil {
			return false
		}
		for _, p := range []string{"/usr/bin/fusermount", "/usr/bin/fusermount3"} {
			if _, err := os.Stat(p); err == nil {
				return true
			}
		}
		return false
	default:
		return false
	}
}

// TestKernelMountSmoke exercises a real go-fuse mount when the FUSE kernel
// module/device is available. The rest of this package's tests use fakeAgent
// and cover filesystem logic without requiring a kernel mount.
func TestKernelMountSmoke(t *testing.T) {
	if !kernelFUSEAvailable() {
		t.Skip("FUSE kernel support unavailable; skipping real mount (mocked FUSE tests still run)")
	}

	agent := newFakeAgent()
	fs := newWithAgent(agent, false, 0, 0)
	mountpoint := t.TempDir()

	pfs := pathfs.NewPathNodeFs(fs, nil)
	server, _, err := nodefs.MountRoot(mountpoint, pfs.Root(), &nodefs.Options{})
	if err != nil {
		t.Skipf("FUSE mount unavailable: %v", err)
	}
	done := make(chan struct{})
	go func() {
		server.Serve()
		close(done)
	}()
	defer func() {
		_ = server.Unmount()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("timed out waiting for FUSE server to stop")
		}
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		data, err := os.ReadFile(filepath.Join(mountpoint, "existing.txt"))
		if err == nil {
			if string(data) != "hello" {
				t.Fatalf("mounted file content = %q, want hello", data)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out reading mounted file: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
