package commands

import (
	"testing"

	pvclient "github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

func TestHeadLines(t *testing.T) {
	tests := []struct {
		name string
		data string
		n    int
		want string
	}{
		{"empty", "", 10, ""},
		{"zero lines", "a\nb\n", 0, ""},
		{"fewer lines than n", "a\nb\n", 10, "a\nb\n"},
		{"exact lines", "a\nb\n", 2, "a\nb\n"},
		{"trailing newline", "a\nb\nc\n", 2, "a\nb\n"},
		{"no trailing newline", "a\nb\nc", 2, "a\nb\n"},
		{"single line no newline", "only", 10, "only"},
		{"blank lines", "\n\n", 1, "\n"},
		{"crlf", "a\r\nb\r\nc\r\n", 2, "a\r\nb\r\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(headLines([]byte(tt.data), tt.n)); got != tt.want {
				t.Fatalf("headLines(%q, %d) = %q, want %q", tt.data, tt.n, got, tt.want)
			}
		})
	}
}

func TestTailLines(t *testing.T) {
	tests := []struct {
		name string
		data string
		n    int
		want string
	}{
		{"empty", "", 10, ""},
		{"zero lines", "a\nb\n", 0, ""},
		{"fewer lines than n", "a\nb\n", 10, "a\nb\n"},
		{"exact lines", "a\nb\n", 2, "a\nb\n"},
		{"trailing newline", "a\nb\nc\n", 2, "b\nc\n"},
		{"no trailing newline", "a\nb\nc", 2, "b\nc"},
		{"single line no newline", "only", 10, "only"},
		{"last line", "a\nb\nc\n", 1, "c\n"},
		{"blank lines", "\n\n", 1, "\n"},
		{"crlf", "a\r\nb\r\nc\r\n", 2, "b\r\nc\r\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(tailLines([]byte(tt.data), tt.n)); got != tt.want {
				t.Fatalf("tailLines(%q, %d) = %q, want %q", tt.data, tt.n, got, tt.want)
			}
		})
	}
}

func TestLineCount(t *testing.T) {
	tests := []struct {
		data string
		want int
	}{
		{"", 0},
		{"\n", 1},
		{"a", 1},
		{"a\n", 1},
		{"a\nb", 2},
		{"a\nb\n", 2},
		{"\n\n", 2},
	}
	for _, tt := range tests {
		if got := lineCount([]byte(tt.data)); got != tt.want {
			t.Fatalf("lineCount(%q) = %d, want %d", tt.data, got, tt.want)
		}
	}
}

func TestHeadTailRequireArgs(t *testing.T) {
	for _, newCmd := range []func(func() (*pvclient.K8sClient, error)) *cobra.Command{NewHeadCmd, NewTailCmd} {
		cmd := newCmd(func() (*pvclient.K8sClient, error) {
			t.Fatal("getK8s should not be called without arguments")
			return nil, nil
		})
		cmd.SilenceErrors = true
		cmd.SilenceUsage = true
		cmd.SetArgs([]string{"demo"})

		if err := cmd.Execute(); err == nil {
			t.Fatalf("%s: expected error with one argument", cmd.Name())
		}
	}
}

func TestHeadTailRejectExtraArgs(t *testing.T) {
	for _, newCmd := range []func(func() (*pvclient.K8sClient, error)) *cobra.Command{NewHeadCmd, NewTailCmd} {
		cmd := newCmd(func() (*pvclient.K8sClient, error) {
			t.Fatal("getK8s should not be called with extra args")
			return nil, nil
		})
		cmd.SilenceErrors = true
		cmd.SilenceUsage = true
		cmd.SetArgs([]string{"demo", "/data/file", "extra"})

		if err := cmd.Execute(); err == nil {
			t.Fatalf("%s: expected error for extra arguments", cmd.Name())
		}
	}
}

func TestHeadTailRejectNegativeLines(t *testing.T) {
	for _, newCmd := range []func(func() (*pvclient.K8sClient, error)) *cobra.Command{NewHeadCmd, NewTailCmd} {
		cmd := newCmd(func() (*pvclient.K8sClient, error) {
			t.Fatal("getK8s should not be called with invalid --lines")
			return nil, nil
		})
		cmd.SilenceErrors = true
		cmd.SilenceUsage = true
		cmd.SetArgs([]string{"demo", "/data/file", "--lines=-1"})

		if err := cmd.Execute(); err == nil {
			t.Fatalf("%s: expected error for negative --lines", cmd.Name())
		}
	}
}
