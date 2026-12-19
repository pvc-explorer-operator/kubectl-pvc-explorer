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
