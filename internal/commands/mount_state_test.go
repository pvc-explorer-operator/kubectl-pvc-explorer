package commands

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMountStatePathDeterministic(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	a := mountStatePath("/tmp/mount-a")
	b := mountStatePath("/tmp/mount-a/")
	c := mountStatePath("/tmp/mount-b")
	if a != b {
		t.Fatalf("path should normalize trailing slash: %q != %q", a, b)
	}
	if a == c {
		t.Fatalf("different mountpoints share path %q", a)
	}
	if !strings.HasPrefix(a, dir) {
		t.Fatalf("state file %q not in temp dir %q", a, dir)
	}
	if !strings.HasSuffix(a, ".pid") {
		t.Fatalf("state file should end in .pid: %q", a)
	}
}

func TestAcquireMountStateLifecycle(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	mountpoint := filepath.Join(t.TempDir(), "mnt")
	alive := func(int) bool { return true }
	unmount := func(string) error {
		t.Fatal("unmount should not be called with no stale file")
		return nil
	}

	state, err := acquireMountState(mountpoint, "demo/data", 1234, alive, unmount)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	data, err := os.ReadFile(state.path)
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	var rec mountRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	if rec.PID != 1234 || rec.Explorer != "demo/data" || rec.Mountpoint != absMountpoint(mountpoint) || rec.StartedAt.IsZero() {
		t.Fatalf("unexpected record: %+v", rec)
	}

	// A second mount while the owner is alive must be rejected.
	if _, err := acquireMountState(mountpoint, "demo/other", 5678, alive, unmount); err == nil {
		t.Fatal("expected lock conflict for live owner")
	} else if !strings.Contains(err.Error(), "1234") || !strings.Contains(err.Error(), "demo/data") {
		t.Fatalf("unexpected conflict error: %v", err)
	}

	state.Release()
	if _, err := os.Stat(state.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("state file should be removed after release: %v", err)
	}
}

func TestAcquireMountStateReclaimsStaleMount(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	mountpoint := filepath.Join(t.TempDir(), "mnt")
	staleRec := mountRecord{
		PID:        424242,
		Mountpoint: mountpoint,
		Explorer:   "demo/data",
		StartedAt:  time.Now().Add(-time.Hour),
	}
	data, err := json.Marshal(staleRec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mountStatePath(mountpoint), data, 0600); err != nil {
		t.Fatal(err)
	}

	var unmounted []string
	unmount := func(p string) error {
		unmounted = append(unmounted, p)
		return nil
	}
	dead := func(pid int) bool { return false }

	state, err := acquireMountState(mountpoint, "demo/data", 777, dead, unmount)
	if err != nil {
		t.Fatalf("acquire stale: %v", err)
	}
	defer state.Release()
	if len(unmounted) != 1 || unmounted[0] != mountpoint {
		t.Fatalf("unmounted = %v, want [%s]", unmounted, mountpoint)
	}
	rec, err := readMountRecord(state.path)
	if err != nil {
		t.Fatalf("read reclaimed state: %v", err)
	}
	if rec.PID != 777 {
		t.Fatalf("reclaimed pid = %d, want 777", rec.PID)
	}
}

func TestAcquireMountStateReclaimsCorruptFile(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	mountpoint := filepath.Join(t.TempDir(), "mnt")
	if err := os.WriteFile(mountStatePath(mountpoint), []byte("not-json"), 0600); err != nil {
		t.Fatal(err)
	}
	var unmounted []string
	state, err := acquireMountState(mountpoint, "demo/data", 99, func(int) bool { return true }, func(p string) error {
		unmounted = append(unmounted, p)
		return nil
	})
	if err != nil {
		t.Fatalf("acquire corrupt: %v", err)
	}
	defer state.Release()
	if len(unmounted) != 1 || unmounted[0] != mountpoint {
		t.Fatalf("unmounted = %v, want [%s]", unmounted, mountpoint)
	}
}

func TestReleaseDoesNotRemoveOthersState(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	mountpoint := filepath.Join(t.TempDir(), "mnt")
	state, err := acquireMountState(mountpoint, "demo/data", 1, func(int) bool { return false }, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate another process replacing the record.
	other, err := acquireMountState(mountpoint, "demo/data", 2, func(int) bool { return false }, nil)
	if err != nil {
		t.Fatal(err)
	}
	state.Release()
	if _, err := os.Stat(other.path); err != nil {
		t.Fatalf("other state removed by stale release: %v", err)
	}
	other.Release()
}

func TestMultipleSimultaneousMountStates(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	root := t.TempDir()
	mountA := filepath.Join(root, "mount-a")
	mountB := filepath.Join(root, "mount-b")
	alive := func(int) bool { return true }
	noUnmount := func(string) error { return nil }

	stateA, err := acquireMountState(mountA, "ns/data", 101, alive, noUnmount)
	if err != nil {
		t.Fatalf("acquire mount A: %v", err)
	}
	stateB, err := acquireMountState(mountB, "ns/logs", 102, alive, noUnmount)
	if err != nil {
		stateA.Release()
		t.Fatalf("acquire mount B: %v", err)
	}
	if stateA.path == stateB.path {
		t.Fatalf("different mountpoints shared state file %q", stateA.path)
	}

	// Each mount point stays independently locked.
	if _, err := acquireMountState(mountA, "ns/other", 103, alive, noUnmount); err == nil {
		t.Fatal("expected mount A to remain locked")
	}
	if _, err := acquireMountState(mountB, "ns/other", 103, alive, noUnmount); err == nil {
		t.Fatal("expected mount B to remain locked")
	}

	// Releasing one mount does not affect the other.
	stateA.Release()
	if _, err := os.Stat(stateA.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("mount A state not released: %v", err)
	}
	if _, err := os.Stat(stateB.path); err != nil {
		t.Fatalf("mount B state affected by release of A: %v", err)
	}
	stateB.Release()
}
