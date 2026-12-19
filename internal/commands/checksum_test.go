package commands

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
)

func TestSha256FileAndReader(t *testing.T) {
	p := filepath.Join(t.TempDir(), "data.txt")
	if err := os.WriteFile(p, []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("%x", sha256.Sum256([]byte("hello")))
	got, err := sha256File(p)
	if err != nil {
		t.Fatalf("sha256File: %v", err)
	}
	if got != want {
		t.Fatalf("sha256File = %q, want %q", got, want)
	}
	gotReader, err := sha256Reader(strings.NewReader("hello"))
	if err != nil {
		t.Fatalf("sha256Reader: %v", err)
	}
	if gotReader != want {
		t.Fatalf("sha256Reader = %q, want %q", gotReader, want)
	}
}

func TestVerifyChecksumsMatch(t *testing.T) {
	var out, errOut bytes.Buffer
	opts := cpOptions{out: &out, progressOut: &errOut}
	if err := verifyChecksums(opts, "src", "dst", "abc", "abc"); err != nil {
		t.Fatalf("verifyChecksums: %v", err)
	}
	if out.Len() != 0 || errOut.Len() != 0 {
		t.Fatalf("unexpected output out=%q err=%q", out.String(), errOut.String())
	}
}

func TestVerifyChecksumsMismatchWarns(t *testing.T) {
	var errOut bytes.Buffer
	opts := cpOptions{out: &bytes.Buffer{}, progressOut: &errOut}
	err := verifyChecksums(opts, "src:/a", "dst:/b", "aaa", "bbb")
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected mismatch error, got %v", err)
	}
	warning := errOut.String()
	for _, want := range []string{"WARNING: checksum mismatch", "src:/a", "dst:/b", "aaa", "bbb"} {
		if !strings.Contains(warning, want) {
			t.Fatalf("warning %q missing %q", warning, want)
		}
	}
}

func TestVerifyChecksumsWarningFallsBackToOut(t *testing.T) {
	var out bytes.Buffer
	err := verifyChecksums(cpOptions{out: &out}, "src", "dst", "aaa", "bbb")
	if err == nil {
		t.Fatal("expected mismatch error")
	}
	if !strings.Contains(out.String(), "WARNING: checksum mismatch") {
		t.Fatalf("warning not written to out: %q", out.String())
	}
}

func TestCpChecksumFlag(t *testing.T) {
	cmd := NewCpCmd(func() (*client.K8sClient, error) {
		t.Fatal("getK8s should not be called for flag check")
		return nil, nil
	})
	f := cmd.Flags().Lookup("checksum")
	if f == nil {
		t.Fatal("expected --checksum flag")
	}
	if f.DefValue != "false" {
		t.Fatalf("expected checksum default false, got %q", f.DefValue)
	}
}
