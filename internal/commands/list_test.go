package commands

import (
	"bytes"
	"strings"
	"testing"

	pvclient "github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	pvcv1 "github.com/pvc-explorer-operator/pvc-explorer/api/v1alpha1"
	"github.com/spf13/cobra"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	crclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func testListK8s(t *testing.T) *pvclient.K8sClient {
	t.Helper()
	objects := []crclient.Object{
		&pvcv1.PVCExplorer{
			ObjectMeta: metav1.ObjectMeta{Name: "default-pvc", Namespace: "default"},
			Spec:       pvcv1.PVCExplorerSpec{PVCName: "pvc-a"},
		},
		&pvcv1.PVCExplorer{
			ObjectMeta: metav1.ObjectMeta{Name: "other-pvc", Namespace: "other"},
			Spec:       pvcv1.PVCExplorerSpec{PVCName: "pvc-b"},
		},
	}
	fakeClient := fake.NewClientBuilder().WithScheme(pvclient.Scheme).WithObjects(objects...).Build()
	return &pvclient.K8sClient{Client: fakeClient}
}

func newTestListCmd(getK8s func() (*pvclient.K8sClient, error)) *cobra.Command {
	cmd := NewListCmd(getK8s)
	cmd.Flags().StringP("namespace", "n", "", "Kubernetes namespace")
	return cmd
}

func TestListAllNamespaces(t *testing.T) {
	var out bytes.Buffer
	cmd := newTestListCmd(func() (*pvclient.K8sClient, error) { return testListK8s(t), nil })
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"-A"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "default-pvc") || !strings.Contains(got, "other-pvc") {
		t.Fatalf("expected explorers from all namespaces, got:\n%s", got)
	}
}

func TestListSingleNamespace(t *testing.T) {
	var out bytes.Buffer
	cmd := newTestListCmd(func() (*pvclient.K8sClient, error) { return testListK8s(t), nil })
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"-n", "other"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	got := out.String()
	if strings.Contains(got, "default-pvc") || !strings.Contains(got, "other-pvc") {
		t.Fatalf("expected only explorer from namespace 'other', got:\n%s", got)
	}
}

func TestListDefaultNamespace(t *testing.T) {
	t.Setenv("PVC_EXPLORER_NAMESPACE", "")
	var out bytes.Buffer
	cmd := newTestListCmd(func() (*pvclient.K8sClient, error) { return testListK8s(t), nil })
	cmd.SetOut(&out)
	cmd.SetArgs([]string{})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "default-pvc") || strings.Contains(got, "other-pvc") {
		t.Fatalf("expected only explorer from default namespace, got:\n%s", got)
	}
}

func TestListAllNamespacesMutuallyExclusiveWithNamespace(t *testing.T) {
	cmd := newTestListCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called on flag conflict")
		return nil, nil
	})
	cmd.SetArgs([]string{"-A", "-n", "default"})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true

	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error when combining -A and -n")
	}
}
