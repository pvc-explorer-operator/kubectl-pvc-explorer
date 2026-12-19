package commands

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// mountRecord is persisted in the per-mount PID/lock file while a mount is
// active. If the process dies without cleaning up, the next mount can detect
// the dead PID, unmount the stale mount point, and reclaim the lock.
type mountRecord struct {
	PID        int       `json:"pid"`
	Mountpoint string    `json:"mountpoint"`
	Explorer   string    `json:"explorer,omitempty"`
	StartedAt  time.Time `json:"startedAt"`
}

type mountState struct {
	path string
	pid  int
}

func absMountpoint(mountpoint string) string {
	if abs, err := filepath.Abs(mountpoint); err == nil {
		return abs
	}
	return mountpoint
}

func mountStatePath(mountpoint string) string {
	sum := sha256.Sum256([]byte(absMountpoint(mountpoint)))
	name := "kubectl-pvc-mount-" + hex.EncodeToString(sum[:8]) + ".pid"
	return filepath.Join(os.TempDir(), name)
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// unmountMountpoint best-effort unmounts a stale mount point left behind by a
// crashed mount process.
func unmountMountpoint(mountpoint string) error {
	unmountErr := syscall.Unmount(mountpoint, 0)
	if unmountErr == nil {
		return nil
	}
	for _, name := range []string{"umount", "fusermount3", "fusermount"} {
		bin, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		var args []string
		if name == "umount" {
			args = []string{mountpoint}
		} else {
			args = []string{"-u", mountpoint}
		}
		if out, err := exec.Command(bin, args...).CombinedOutput(); err == nil {
			return nil
		} else if len(out) > 0 {
			unmountErr = fmt.Errorf("%s: %s", name, string(out))
		}
	}
	return unmountErr
}

func readMountRecord(path string) (mountRecord, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return mountRecord{}, err
	}
	var rec mountRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return mountRecord{}, nil
	}
	return rec, nil
}

// acquireMountState claims the per-mount lock file. If an existing lock
// belongs to a live process it fails; if the owner is gone, the stale mount
// is unmounted and the lock is reclaimed.
func acquireMountState(
	mountpoint, explorer string,
	pid int,
	isAlive func(int) bool,
	unmount func(string) error,
) (*mountState, error) {
	path := mountStatePath(mountpoint)
	if data, err := os.ReadFile(path); err == nil {
		var rec mountRecord
		parseErr := json.Unmarshal(data, &rec)
		if parseErr == nil && rec.PID > 0 && isAlive(rec.PID) {
			owner := rec.Explorer
			if owner == "" {
				owner = "unknown explorer"
			}
			return nil, fmt.Errorf("mountpoint %s is already locked by running process %d (%s)", mountpoint, rec.PID, owner)
		}
		staleMount := mountpoint
		if parseErr == nil && rec.Mountpoint != "" {
			staleMount = rec.Mountpoint
		}
		if unmount != nil {
			_ = unmount(staleMount)
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("remove stale mount state %s: %w", path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read mount state %s: %w", path, err)
	}

	rec := mountRecord{
		PID:        pid,
		Mountpoint: absMountpoint(mountpoint),
		Explorer:   explorer,
		StartedAt:  time.Now().UTC(),
	}
	data, err := json.Marshal(rec)
	if err != nil {
		return nil, fmt.Errorf("encode mount state: %w", err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("mountpoint %s is already locked (concurrent mount?)", mountpoint)
		}
		return nil, fmt.Errorf("create mount state %s: %w", path, err)
	}
	if _, werr := f.Write(data); werr != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return nil, fmt.Errorf("write mount state %s: %w", path, werr)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return nil, fmt.Errorf("close mount state %s: %w", path, err)
	}
	return &mountState{path: path, pid: pid}, nil
}

func (s *mountState) Release() {
	if s == nil || s.path == "" {
		return
	}
	rec, err := readMountRecord(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return
		}
		return
	}
	if rec.PID == s.pid {
		_ = os.Remove(s.path)
	}
}
