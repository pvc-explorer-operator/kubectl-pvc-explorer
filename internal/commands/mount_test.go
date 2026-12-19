package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	pvcv1 "github.com/pvc-explorer-operator/pvc-explorer/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestMountReadOnly(t *testing.T) {
	ro := &pvcv1.PVCExplorer{
		ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns"},
		Status:     pvcv1.PVCExplorerStatus{Mount: pvcv1.MountStatus{ReadOnly: true, AccessMode: "ReadWriteOnce"}},
	}
	rw := &pvcv1.PVCExplorer{
		ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns"},
		Status:     pvcv1.PVCExplorerStatus{Mount: pvcv1.MountStatus{ReadOnly: false, AccessMode: "ReadWriteMany"}},
	}
	rox := &pvcv1.PVCExplorer{
		ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns"},
		Status:     pvcv1.PVCExplorerStatus{Mount: pvcv1.MountStatus{ReadOnly: true, AccessMode: "ReadOnlyMany"}},
	}

	if readonly, err := mountReadOnly(ro, false); err != nil || !readonly {
		t.Fatalf("ro without override = %v, %v; want true, nil", readonly, err)
	}
	if readonly, err := mountReadOnly(rw, false); err != nil || readonly {
		t.Fatalf("rw without override = %v, %v; want false, nil", readonly, err)
	}
	if readonly, err := mountReadOnly(ro, true); err != nil || readonly {
		t.Fatalf("ro with override = %v, %v; want false, nil", readonly, err)
	}
	if readonly, err := mountReadOnly(rox, true); err == nil || readonly {
		t.Fatalf("rox with override = %v, %v; want error", readonly, err)
	} else if !strings.Contains(err.Error(), "read-only PVC") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestMountReadwriteFlag(t *testing.T) {
	cmd := NewMountCmd(func() (*client.K8sClient, error) { return nil, nil })
	f := cmd.Flags().Lookup("readwrite")
	if f == nil {
		t.Fatal("expected --readwrite flag")
	}
	if f.DefValue != "false" {
		t.Fatalf("default = %q, want false", f.DefValue)
	}
}

func TestDetectFUSE(t *testing.T) {
	existsIn := func(paths ...string) func(string) bool {
		set := map[string]bool{}
		for _, p := range paths {
			set[p] = true
		}
		return func(p string) bool { return set[p] }
	}

	if err := detectFUSE("darwin", existsIn(macFUSEPath)); err != nil {
		t.Fatalf("macFUSE not detected: %v", err)
	}
	if err := detectFUSE("darwin", existsIn(fuseTPath)); err != nil {
		t.Fatalf("FUSE-T not detected: %v", err)
	}
	err := detectFUSE("darwin", existsIn())
	if err == nil {
		t.Fatal("expected error when no macOS FUSE implementation is present")
	}
	for _, want := range []string{"macFUSE", "FUSE-T", "no FUSE implementation found"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error missing %q: %v", want, err)
		}
	}

	if err := detectFUSE("linux", existsIn("/usr/bin/fusermount")); err != nil {
		t.Fatalf("fusermount not detected: %v", err)
	}
	if err := detectFUSE("linux", existsIn("/usr/bin/fusermount3")); err != nil {
		t.Fatalf("fusermount3 not detected: %v", err)
	}
	if err := detectFUSE("linux", existsIn()); err == nil || !strings.Contains(err.Error(), "libfuse") {
		t.Fatalf("expected libfuse error, got %v", err)
	}
	if err := detectFUSE("freebsd", existsIn()); err != nil {
		t.Fatalf("unexpected error on unsupported check path: %v", err)
	}
}

func TestPrepareMountpoint(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "new", "mnt")
	if err := prepareMountpoint(dir); err != nil {
		t.Fatalf("prepare new mountpoint: %v", err)
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		t.Fatalf("mountpoint was not created as directory: %v", err)
	}
	if err := prepareMountpoint(""); err == nil {
		t.Fatal("expected error for empty mountpoint")
	}
	if err := prepareMountpoint("/"); err == nil {
		t.Fatal("expected error for filesystem root")
	}
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := prepareMountpoint(file); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("expected not-a-directory error, got %v", err)
	}
}

func TestMountCacheTTLFlag(t *testing.T) {
	cmd := NewMountCmd(func() (*client.K8sClient, error) { return nil, nil })
	f := cmd.Flags().Lookup("cache-ttl")
	if f == nil {
		t.Fatal("expected --cache-ttl flag")
	}
	if f.DefValue != "30s" {
		t.Fatalf("default cache-ttl = %q, want 30s", f.DefValue)
	}
}
