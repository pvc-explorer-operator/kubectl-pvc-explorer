package commands

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	pvcv1 "github.com/pvc-explorer-operator/pvc-explorer/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestSleepSetsScaledToZeroAndClearsIdleDeadline(t *testing.T) {
	t.Setenv("PVC_EXPLORER_NAMESPACE", "")
	explorer := &pvcv1.PVCExplorer{
		ObjectMeta: metav1.ObjectMeta{
			Name:        "demo",
			Namespace:   "default",
			Annotations: map[string]string{"pvcexplorer.io/idle-deadline": "2026-01-01T00:00:00Z"},
		},
		Spec: pvcv1.PVCExplorerSpec{Mode: pvcv1.ExplorerModeDeployment},
	}
	fc := fake.NewClientBuilder().WithScheme(client.Scheme).WithObjects(explorer).Build()
	k8s := &client.K8sClient{Client: fc}

	var out bytes.Buffer
	cmd := NewSleepCmd(func() (*client.K8sClient, error) { return k8s, nil })
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"demo"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("sleep: %v", err)
	}
	if got := out.String(); !strings.Contains(got, "Sleeping default/demo") || !strings.Contains(got, "done") {
		t.Fatalf("unexpected output: %q", got)
	}
	var got pvcv1.PVCExplorer
	if err := fc.Get(t.Context(), types.NamespacedName{Namespace: "default", Name: "demo"}, &got); err != nil {
		t.Fatalf("get explorer: %v", err)
	}
	if got.Spec.Mode != pvcv1.ExplorerModeScaledToZero {
		t.Fatalf("mode = %q, want ScaledToZero", got.Spec.Mode)
	}
	if _, ok := got.Annotations["pvcexplorer.io/idle-deadline"]; ok {
		t.Fatalf("idle-deadline annotation not removed: %v", got.Annotations)
	}
}

func TestSleepMissingExplorer(t *testing.T) {
	t.Setenv("PVC_EXPLORER_NAMESPACE", "")
	fc := fake.NewClientBuilder().WithScheme(client.Scheme).Build()
	k8s := &client.K8sClient{Client: fc}
	cmd := NewSleepCmd(func() (*client.K8sClient, error) { return k8s, nil })
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetArgs([]string{"missing"})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "sleep") {
		t.Fatalf("expected sleep error, got %v", err)
	}
}

func TestSleepRequiresName(t *testing.T) {
	cmd := NewSleepCmd(func() (*client.K8sClient, error) {
		t.Fatal("getK8s should not be called")
		return nil, nil
	})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err == nil {
		t.Fatal("expected arg validation error")
	}
}

func TestSleepGetK8sError(t *testing.T) {
	cmd := NewSleepCmd(func() (*client.K8sClient, error) { return nil, errors.New("no kubeconfig") })
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetArgs([]string{"demo"})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "no kubeconfig") {
		t.Fatalf("expected getK8s error, got %v", err)
	}
}
