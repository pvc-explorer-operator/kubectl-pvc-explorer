package commands

import (
	"bytes"
	"strings"
	"testing"

	pvclient "github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	pvcv1 "github.com/pvc-explorer-operator/pvc-explorer/api/v1alpha1"
	"github.com/spf13/cobra"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func newTestDeleteCmd(getK8s func() (*pvclient.K8sClient, error)) *cobra.Command {
	cmd := NewDeleteCmd(getK8s)
	cmd.Flags().StringP("namespace", "n", "", "Kubernetes namespace")
	return cmd
}

func TestDeleteConfirmed(t *testing.T) {
	t.Setenv("PVC_EXPLORER_NAMESPACE", "")
	explorer := &pvcv1.PVCExplorer{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "default"}}
	fakeClient := fake.NewClientBuilder().WithScheme(pvclient.Scheme).WithObjects(explorer).Build()
	k8s := &pvclient.K8sClient{Client: fakeClient}

	var out, errOut bytes.Buffer
	cmd := newTestDeleteCmd(func() (*pvclient.K8sClient, error) { return k8s, nil })
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetIn(strings.NewReader("y\n"))
	cmd.SetArgs([]string{"demo"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if !strings.Contains(out.String(), "PVCExplorer default/demo deleted") {
		t.Fatalf("unexpected output: %q", out.String())
	}
	if !strings.Contains(errOut.String(), "Delete PVCExplorer default/demo?") {
		t.Fatalf("expected confirmation prompt, got: %q", errOut.String())
	}
	err := fakeClient.Get(t.Context(), types.NamespacedName{Namespace: "default", Name: "demo"}, &pvcv1.PVCExplorer{})
	if !apierrors.IsNotFound(err) {
		t.Fatalf("expected explorer to be deleted, got %v", err)
	}
}

func TestDeleteAborted(t *testing.T) {
	t.Setenv("PVC_EXPLORER_NAMESPACE", "")
	explorer := &pvcv1.PVCExplorer{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "default"}}
	fakeClient := fake.NewClientBuilder().WithScheme(pvclient.Scheme).WithObjects(explorer).Build()
	k8s := &pvclient.K8sClient{Client: fakeClient}

	var out, errOut bytes.Buffer
	cmd := newTestDeleteCmd(func() (*pvclient.K8sClient, error) { return k8s, nil })
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetIn(strings.NewReader("n\n"))
	cmd.SetArgs([]string{"demo"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if !strings.Contains(out.String(), "aborted") {
		t.Fatalf("expected abort message, got: %q", out.String())
	}
	if err := fakeClient.Get(t.Context(), types.NamespacedName{Namespace: "default", Name: "demo"}, &pvcv1.PVCExplorer{}); err != nil {
		t.Fatalf("expected explorer to remain, got %v", err)
	}
}

func TestDeleteDefaultNoOnEmptyInput(t *testing.T) {
	t.Setenv("PVC_EXPLORER_NAMESPACE", "")
	explorer := &pvcv1.PVCExplorer{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "default"}}
	fakeClient := fake.NewClientBuilder().WithScheme(pvclient.Scheme).WithObjects(explorer).Build()
	k8s := &pvclient.K8sClient{Client: fakeClient}

	var out, errOut bytes.Buffer
	cmd := newTestDeleteCmd(func() (*pvclient.K8sClient, error) { return k8s, nil })
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetIn(strings.NewReader(""))
	cmd.SetArgs([]string{"demo"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if !strings.Contains(out.String(), "aborted") {
		t.Fatalf("expected abort message, got: %q", out.String())
	}
	if err := fakeClient.Get(t.Context(), types.NamespacedName{Namespace: "default", Name: "demo"}, &pvcv1.PVCExplorer{}); err != nil {
		t.Fatalf("expected explorer to remain, got %v", err)
	}
}

func TestDeleteYesSkipsPrompt(t *testing.T) {
	t.Setenv("PVC_EXPLORER_NAMESPACE", "")
	explorer := &pvcv1.PVCExplorer{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "default"}}
	fakeClient := fake.NewClientBuilder().WithScheme(pvclient.Scheme).WithObjects(explorer).Build()
	k8s := &pvclient.K8sClient{Client: fakeClient}

	var out, errOut bytes.Buffer
	cmd := newTestDeleteCmd(func() (*pvclient.K8sClient, error) { return k8s, nil })
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetIn(strings.NewReader("n\n"))
	cmd.SetArgs([]string{"demo", "--yes"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if errOut.Len() != 0 {
		t.Fatalf("expected no prompt with --yes, got: %q", errOut.String())
	}
	if !strings.Contains(out.String(), "PVCExplorer default/demo deleted") {
		t.Fatalf("unexpected output: %q", out.String())
	}
	if err := fakeClient.Get(t.Context(), types.NamespacedName{Namespace: "default", Name: "demo"}, &pvcv1.PVCExplorer{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected explorer to be deleted, got %v", err)
	}
}

func TestDeleteNamespaceFlag(t *testing.T) {
	explorer := &pvcv1.PVCExplorer{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "other"}}
	fakeClient := fake.NewClientBuilder().WithScheme(pvclient.Scheme).WithObjects(explorer).Build()
	k8s := &pvclient.K8sClient{Client: fakeClient}

	var out, errOut bytes.Buffer
	cmd := newTestDeleteCmd(func() (*pvclient.K8sClient, error) { return k8s, nil })
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs([]string{"demo", "-n", "other", "--yes"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if !strings.Contains(out.String(), "PVCExplorer other/demo deleted") {
		t.Fatalf("unexpected output: %q", out.String())
	}
	if err := fakeClient.Get(t.Context(), types.NamespacedName{Namespace: "other", Name: "demo"}, &pvcv1.PVCExplorer{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected explorer to be deleted, got %v", err)
	}
}

func TestDeleteRequiresName(t *testing.T) {
	cmd := NewDeleteCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called without a name")
		return nil, nil
	})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true

	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error when name is missing")
	}
}

func TestDeleteRejectsExtraArgs(t *testing.T) {
	cmd := NewDeleteCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called with extra args")
		return nil, nil
	})
	cmd.SetArgs([]string{"demo", "extra"})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true

	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error for extra arguments")
	}
}

func TestDeleteNotFound(t *testing.T) {
	t.Setenv("PVC_EXPLORER_NAMESPACE", "")
	fakeClient := fake.NewClientBuilder().WithScheme(pvclient.Scheme).Build()
	k8s := &pvclient.K8sClient{Client: fakeClient}

	var out, errOut bytes.Buffer
	cmd := newTestDeleteCmd(func() (*pvclient.K8sClient, error) { return k8s, nil })
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs([]string{"missing", "--yes"})

	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error when explorer does not exist")
	}
}
