package commands

import (
	"bytes"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	pvcv1 "github.com/pvc-explorer-operator/pvc-explorer/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestWakeWaitInterruptExitsCleanly(t *testing.T) {
	explorer := &pvcv1.PVCExplorer{
		ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "default"},
		Spec:       pvcv1.PVCExplorerSpec{PVCName: "data"},
	}
	fakeClient := fake.NewClientBuilder().
		WithScheme(client.Scheme).
		WithObjects(explorer).
		Build()
	k8s := &client.K8sClient{Client: fakeClient}

	out := &lockedBuffer{}
	cmd := NewWakeCmd(func() (*client.K8sClient, error) { return k8s, nil })
	cmd.SetOut(out)
	cmd.SetErr(out)
	cmd.SetArgs([]string{"demo", "--wait", "10s"})

	done := make(chan error, 1)
	go func() { done <- cmd.Execute() }()

	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(out.String(), "Waiting up to") {
		if time.Now().After(deadline) {
			t.Fatalf("wake command did not start waiting; output: %q", out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}

	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatalf("send SIGINT: %v", err)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("expected clean exit after interrupt, got error: %v\noutput: %q", err, out.String())
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("wake command did not exit after SIGINT; output: %q", out.String())
	}

	got := out.String()
	if !strings.Contains(got, "Interrupted") {
		t.Fatalf("expected interrupt message, output: %q", got)
	}
	if strings.Contains(got, "Usage:") {
		t.Fatalf("usage should not be printed on interrupt, output: %q", got)
	}
}
