package commands

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	pvclient "github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	pvcv1 "github.com/pvc-explorer-operator/pvc-explorer/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	crclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	sigsyaml "sigs.k8s.io/yaml"
)

func testScope(name string, namespaces, explorers int) *pvcv1.PVCExplorerScope {
	return &pvcv1.PVCExplorerScope{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: pvcv1.PVCExplorerScopeSpec{
			Namespaces:     pvcv1.ScopeNamespacesSpec{Names: []string{"demo"}},
			Discovery:      pvcv1.ScopeDiscoverySpec{Mode: pvcv1.DiscoveryModeAuto},
			DeletionPolicy: pvcv1.DeletionPolicyCleanup,
		},
		Status: pvcv1.PVCExplorerScopeStatus{
			NamespaceCount: namespaces,
			ExplorerCount:  explorers,
		},
	}
}

func testScopeK8s(t *testing.T, objs ...crclient.Object) *pvclient.K8sClient {
	t.Helper()
	fc := fake.NewClientBuilder().WithScheme(pvclient.Scheme).WithObjects(objs...).Build()
	return &pvclient.K8sClient{Client: fc}
}

func TestScopeListTable(t *testing.T) {
	var out bytes.Buffer
	cmd := NewScopeCmd(func() (*pvclient.K8sClient, error) {
		return testScopeK8s(t,
			testScope("prod", 3, 12),
			testScope("staging", 1, 4),
		), nil
	})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"list"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	got := out.String()
	for _, want := range []string{"NAME", "NAMESPACES", "EXPLORERS", "prod", "staging", "12", "4"} {
		if !strings.Contains(got, want) {
			t.Fatalf("output missing %q:\n%s", want, got)
		}
	}
	if strings.Index(got, "prod") > strings.Index(got, "staging") {
		t.Fatalf("expected scopes sorted by name:\n%s", got)
	}
}

func TestScopeListWide(t *testing.T) {
	var out bytes.Buffer
	cmd := NewScopeCmd(func() (*pvclient.K8sClient, error) {
		return testScopeK8s(t, testScope("prod", 2, 5)), nil
	})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"list", "-o", "wide"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	got := out.String()
	for _, want := range []string{"DELETION POLICY", "DISCOVERY", "Cleanup", "Auto"} {
		if !strings.Contains(got, want) {
			t.Fatalf("wide output missing %q:\n%s", want, got)
		}
	}
}

func TestScopeListJSONAndYAML(t *testing.T) {
	for _, format := range []string{"json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			var out bytes.Buffer
			cmd := NewScopeCmd(func() (*pvclient.K8sClient, error) {
				return testScopeK8s(t, testScope("prod", 2, 5)), nil
			})
			cmd.SetOut(&out)
			cmd.SetArgs([]string{"list", "-o", format})
			if err := cmd.Execute(); err != nil {
				t.Fatalf("execute: %v", err)
			}
			var got []pvclient.ScopeSummary
			var err error
			if format == "json" {
				err = json.Unmarshal(out.Bytes(), &got)
			} else {
				err = sigsyaml.Unmarshal(out.Bytes(), &got)
			}
			if err != nil {
				t.Fatalf("decode %s: %v\n%s", format, err, out.String())
			}
			if len(got) != 1 || got[0].Name != "prod" || got[0].NamespaceCount != 2 || got[0].ExplorerCount != 5 {
				t.Fatalf("unexpected summary: %+v", got)
			}
		})
	}
}

func TestScopeListInvalidOutput(t *testing.T) {
	cmd := NewScopeCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called for invalid output format")
		return nil, nil
	})
	cmd.SetArgs([]string{"list", "-o", "table"})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	if err := cmd.Execute(); err == nil {
		t.Fatal("expected invalid output format error")
	}
}

func TestScopeSchemeRegistered(t *testing.T) {
	if !pvclient.Scheme.Recognizes(pvcv1.GroupVersion.WithKind("PVCExplorerScope")) {
		t.Fatal("PVCExplorerScope scheme not registered")
	}
	if !pvclient.Scheme.Recognizes(pvcv1.GroupVersion.WithKind("PVCExplorerScopeList")) {
		t.Fatal("PVCExplorerScopeList scheme not registered")
	}
}

func TestScopeInfo(t *testing.T) {
	scope := testScope("prod", 2, 5)
	scope.Spec.Namespaces.LabelSelector = &metav1.LabelSelector{MatchLabels: map[string]string{"env": "prod"}}
	scope.Spec.Discovery.Mode = pvcv1.DiscoveryModeExplicit
	scope.Spec.Discovery.PVCNames = []string{"data", "logs"}
	scope.Spec.Discovery.ExcludePVCs = []string{"tmp-*"}
	scope.Spec.Defaults = pvcv1.ScopeDefaultsSpec{
		Mode:    pvcv1.ExplorerModeScaledToZero,
		Image:   "agent:v1",
		ForceRW: true,
		Scaling: pvcv1.ScopeScalingSpec{
			IdleTimeout:    "15m",
			StartupTimeout: "90s",
		},
		MountStrategy: pvcv1.ScopeMountStrategySpec{
			AllowNodeAffinity:  true,
			FallbackOnConflict: pvcv1.FallbackPolicyPending,
		},
	}
	scope.Status.ObservedGeneration = 7

	var out bytes.Buffer
	cmd := NewScopeCmd(func() (*pvclient.K8sClient, error) {
		return testScopeK8s(t, scope), nil
	})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"info", "prod"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	got := out.String()
	for _, want := range []string{
		"SPEC:", "Namespaces:", "env=prod", "Discovery:", "Explicit",
		"data, logs", "tmp-*", "Defaults:", "agent:v1", "15m", "90s",
		"STATUS:", "NamespaceCount:", "2", "ExplorerCount:", "5", "7",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("scope info output missing %q:\n%s", want, got)
		}
	}
}

func TestScopeInfoWithExplorers(t *testing.T) {
	scope := testScope("prod", 2, 2)
	e1 := &pvcv1.PVCExplorer{
		ObjectMeta: metav1.ObjectMeta{
			Name: "data", Namespace: "demo",
			Labels: map[string]string{pvclient.ScopeLabelKey: "prod"},
		},
		Spec:   pvcv1.PVCExplorerSpec{PVCName: "pvc-a"},
		Status: pvcv1.PVCExplorerStatus{Phase: pvcv1.ExplorerPhaseRunning, Mount: pvcv1.MountStatus{ReadOnly: true}},
	}
	e2 := &pvcv1.PVCExplorer{
		ObjectMeta: metav1.ObjectMeta{
			Name: "logs", Namespace: "other",
			Labels: map[string]string{pvclient.ScopeLabelKey: "prod"},
		},
		Spec:   pvcv1.PVCExplorerSpec{PVCName: "pvc-b"},
		Status: pvcv1.PVCExplorerStatus{Phase: pvcv1.ExplorerPhaseScaledToZero},
	}
	other := &pvcv1.PVCExplorer{
		ObjectMeta: metav1.ObjectMeta{
			Name: "ignored", Namespace: "demo",
			Labels: map[string]string{pvclient.ScopeLabelKey: "staging"},
		},
	}

	var out bytes.Buffer
	cmd := NewScopeCmd(func() (*pvclient.K8sClient, error) {
		return testScopeK8s(t, scope, e1, e2, other), nil
	})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"info", "prod", "--explorers"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	got := out.String()
	for _, want := range []string{"EXPLORERS:", "data", "demo", "pvc-a", "Running", "true", "logs", "other", "pvc-b"} {
		if !strings.Contains(got, want) {
			t.Fatalf("scope info --explorers output missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "ignored") {
		t.Fatalf("scope info listed explorer from another scope:\n%s", got)
	}
}

func TestScopeInfoStructured(t *testing.T) {
	scope := testScope("prod", 2, 5)
	for _, format := range []string{"json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			var out bytes.Buffer
			cmd := NewScopeCmd(func() (*pvclient.K8sClient, error) {
				return testScopeK8s(t, scope), nil
			})
			cmd.SetOut(&out)
			cmd.SetArgs([]string{"info", "prod", "-o", format})
			if err := cmd.Execute(); err != nil {
				t.Fatalf("execute: %v", err)
			}
			if format == "json" {
				var got pvcv1.PVCExplorerScope
				if err := json.Unmarshal(out.Bytes(), &got); err != nil {
					t.Fatalf("invalid json: %v\n%s", err, out.String())
				}
				if got.Name != "prod" || got.Status.ExplorerCount != 5 {
					t.Fatalf("unexpected scope: %+v", got)
				}
				return
			}
			if !strings.Contains(out.String(), "name: prod") || !strings.Contains(out.String(), "explorerCount: 5") {
				t.Fatalf("unexpected yaml:\n%s", out.String())
			}
		})
	}
}

func TestScopeInfoInvalidOutput(t *testing.T) {
	cmd := NewScopeCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called for invalid output format")
		return nil, nil
	})
	cmd.SetArgs([]string{"info", "prod", "-o", "wide"})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	if err := cmd.Execute(); err == nil {
		t.Fatal("expected invalid output format error")
	}
}

func TestScopeInfoMissing(t *testing.T) {
	cmd := NewScopeCmd(func() (*pvclient.K8sClient, error) {
		return testScopeK8s(t), nil
	})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetArgs([]string{"info", "missing"})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("expected not-found error, got %v", err)
	}
}

func TestScopeLs(t *testing.T) {
	scope := testScope("prod", 2, 3)
	e1 := &pvcv1.PVCExplorer{
		ObjectMeta: metav1.ObjectMeta{
			Name: "data", Namespace: "alpha",
			Labels: map[string]string{pvclient.ScopeLabelKey: "prod"},
		},
		Spec:   pvcv1.PVCExplorerSpec{PVCName: "pvc-a"},
		Status: pvcv1.PVCExplorerStatus{Phase: pvcv1.ExplorerPhaseRunning, Mount: pvcv1.MountStatus{ReadOnly: true}},
	}
	e2 := &pvcv1.PVCExplorer{
		ObjectMeta: metav1.ObjectMeta{
			Name: "logs", Namespace: "beta",
			Labels: map[string]string{pvclient.ScopeLabelKey: "prod"},
		},
		Spec:   pvcv1.PVCExplorerSpec{PVCName: "pvc-b"},
		Status: pvcv1.PVCExplorerStatus{Phase: pvcv1.ExplorerPhaseScaledToZero},
	}
	other := &pvcv1.PVCExplorer{
		ObjectMeta: metav1.ObjectMeta{
			Name: "ignored", Namespace: "alpha",
			Labels: map[string]string{pvclient.ScopeLabelKey: "staging"},
		},
	}
	var out bytes.Buffer
	cmd := NewScopeCmd(func() (*pvclient.K8sClient, error) {
		return testScopeK8s(t, scope, e1, e2, other), nil
	})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"ls", "prod"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	got := out.String()
	for _, want := range []string{
		"NAME", "NAMESPACE", "PVC", "PHASE", "READONLY",
		"data", "alpha", "pvc-a", "Running", "true",
		"logs", "beta", "pvc-b", "ScaledToZero", "false",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("scope ls output missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "ignored") {
		t.Fatalf("scope ls listed explorer from another scope:\n%s", got)
	}
	if strings.Index(got, "alpha") > strings.Index(got, "beta") {
		t.Fatalf("expected explorers sorted by namespace:\n%s", got)
	}
}

func TestScopeLsStructuredAndWide(t *testing.T) {
	scope := testScope("prod", 1, 1)
	e := &pvcv1.PVCExplorer{
		ObjectMeta: metav1.ObjectMeta{
			Name: "data", Namespace: "demo",
			Labels: map[string]string{pvclient.ScopeLabelKey: "prod"},
		},
		Spec:   pvcv1.PVCExplorerSpec{PVCName: "pvc-a"},
		Status: pvcv1.PVCExplorerStatus{Phase: pvcv1.ExplorerPhaseRunning},
	}
	for _, format := range []string{"wide", "json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			var out bytes.Buffer
			cmd := NewScopeCmd(func() (*pvclient.K8sClient, error) {
				return testScopeK8s(t, scope, e), nil
			})
			cmd.SetOut(&out)
			cmd.SetArgs([]string{"ls", "prod", "-o", format})
			if err := cmd.Execute(); err != nil {
				t.Fatalf("execute: %v", err)
			}
			switch format {
			case "wide":
				if !strings.Contains(out.String(), "AGENT ENDPOINT") || !strings.Contains(out.String(), "pvc-a") {
					t.Fatalf("unexpected wide output:\n%s", out.String())
				}
			case "json":
				var got []pvclient.ExplorerSummary
				if err := json.Unmarshal(out.Bytes(), &got); err != nil {
					t.Fatalf("invalid json: %v\n%s", err, out.String())
				}
				if len(got) != 1 || got[0].Name != "data" || got[0].PVCName != "pvc-a" {
					t.Fatalf("unexpected summaries: %+v", got)
				}
			case "yaml":
				if !strings.Contains(out.String(), "name: data") || !strings.Contains(out.String(), "pvcName: pvc-a") {
					t.Fatalf("unexpected yaml:\n%s", out.String())
				}
			}
		})
	}
}

func TestScopeLsEmpty(t *testing.T) {
	var out bytes.Buffer
	cmd := NewScopeCmd(func() (*pvclient.K8sClient, error) {
		return testScopeK8s(t), nil
	})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"ls", "prod"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if !strings.Contains(out.String(), "NAME") {
		t.Fatalf("expected header for empty scope:\n%s", out.String())
	}
}
