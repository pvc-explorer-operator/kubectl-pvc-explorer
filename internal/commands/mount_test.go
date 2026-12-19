package commands

import (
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
