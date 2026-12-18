package commands

import (
	"errors"
	"strings"
	"testing"

	pvclient "github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
)

func TestParseChownSpec(t *testing.T) {
	tests := []struct {
		spec    string
		uid     int
		gid     int
		wantErr bool
	}{
		{"1000", 1000, -1, false},
		{"1000:2000", 1000, 2000, false},
		{" 1000 : 2000 ", 1000, 2000, false},
		{"0:0", 0, 0, false},
		{"", 0, 0, true},
		{"-1", 0, 0, true},
		{"1000:", 0, 0, true},
		{":2000", 0, 0, true},
		{"1000:2000:3000", 0, 0, true},
		{"1000:-1", 0, 0, true},
		{"abc", 0, 0, true},
		{"1000:abc", 0, 0, true},
	}
	for _, tt := range tests {
		uid, gid, err := parseChownSpec(tt.spec)
		if tt.wantErr {
			if err == nil {
				t.Fatalf("parseChownSpec(%q) expected error, got uid=%d gid=%d", tt.spec, uid, gid)
			}
			continue
		}
		if err != nil {
			t.Fatalf("parseChownSpec(%q): %v", tt.spec, err)
		}
		if uid != tt.uid || gid != tt.gid {
			t.Fatalf("parseChownSpec(%q) = %d:%d, want %d:%d", tt.spec, uid, gid, tt.uid, tt.gid)
		}
	}
}

func TestChmodRequiresArgs(t *testing.T) {
	for _, args := range [][]string{{}, {"demo"}, {"demo", "/data/file"}} {
		cmd := NewChmodCmd(func() (*pvclient.K8sClient, error) {
			t.Fatal("getK8s should not be called with missing arguments")
			return nil, nil
		})
		cmd.SilenceErrors = true
		cmd.SilenceUsage = true
		cmd.SetArgs(args)

		if err := cmd.Execute(); err == nil {
			t.Fatalf("expected error for args %v", args)
		}
	}
}

func TestChmodRejectsExtraArgs(t *testing.T) {
	cmd := NewChmodCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called with extra args")
		return nil, nil
	})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetArgs([]string{"demo", "/data/file", "755", "extra"})

	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error for extra arguments")
	}
}

func TestChmodRejectsInvalidMode(t *testing.T) {
	for _, mode := range []string{"abc", "888", "7777", "u+x"} {
		cmd := NewChmodCmd(func() (*pvclient.K8sClient, error) {
			t.Fatal("getK8s should not be called with invalid mode")
			return nil, nil
		})
		cmd.SilenceErrors = true
		cmd.SilenceUsage = true
		cmd.SetArgs([]string{"demo", "/data/file", mode})

		if err := cmd.Execute(); err == nil {
			t.Fatalf("expected error for mode %q", mode)
		}
	}
}

func TestChmodPropagatesK8sError(t *testing.T) {
	cmd := NewChmodCmd(func() (*pvclient.K8sClient, error) {
		return nil, errors.New("k8s boom")
	})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetArgs([]string{"demo", "/data/file", "0644"})

	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "k8s boom") {
		t.Fatalf("expected k8s error, got %v", err)
	}
}

func TestChownRequiresArgs(t *testing.T) {
	for _, args := range [][]string{{}, {"demo"}, {"demo", "/data/file"}} {
		cmd := NewChownCmd(func() (*pvclient.K8sClient, error) {
			t.Fatal("getK8s should not be called with missing arguments")
			return nil, nil
		})
		cmd.SilenceErrors = true
		cmd.SilenceUsage = true
		cmd.SetArgs(args)

		if err := cmd.Execute(); err == nil {
			t.Fatalf("expected error for args %v", args)
		}
	}
}

func TestChownRejectsExtraArgs(t *testing.T) {
	cmd := NewChownCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called with extra args")
		return nil, nil
	})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetArgs([]string{"demo", "/data/file", "1000:2000", "extra"})

	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error for extra arguments")
	}
}

func TestChownRejectsInvalidSpec(t *testing.T) {
	for _, spec := range []string{"abc", "1000:", ":2000", "1000:2000:3000", "-1"} {
		cmd := NewChownCmd(func() (*pvclient.K8sClient, error) {
			t.Fatal("getK8s should not be called with invalid ownership")
			return nil, nil
		})
		cmd.SilenceErrors = true
		cmd.SilenceUsage = true
		cmd.SetArgs([]string{"demo", "/data/file", spec})

		if err := cmd.Execute(); err == nil {
			t.Fatalf("expected error for ownership %q", spec)
		}
	}
}

func TestChownPropagatesK8sError(t *testing.T) {
	for _, spec := range []string{"1000", "1000:2000"} {
		cmd := NewChownCmd(func() (*pvclient.K8sClient, error) {
			return nil, errors.New("k8s boom")
		})
		cmd.SilenceErrors = true
		cmd.SilenceUsage = true
		cmd.SetArgs([]string{"demo", "/data/file", spec})

		err := cmd.Execute()
		if err == nil || !strings.Contains(err.Error(), "k8s boom") {
			t.Fatalf("spec %q: expected k8s error, got %v", spec, err)
		}
	}
}
