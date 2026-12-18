package commands

import (
	"bytes"
	"strings"
	"testing"
	"time"

	pvclient "github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestEventsRequiresName(t *testing.T) {
	cmd := NewEventsCmd(func() (*pvclient.K8sClient, error) {
		t.Fatal("getK8s should not be called without a name")
		return nil, nil
	})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true

	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error when name is missing")
	}
}

func TestEventsRejectsExtraArgs(t *testing.T) {
	cmd := NewEventsCmd(func() (*pvclient.K8sClient, error) {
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

func TestRenderEvents(t *testing.T) {
	events := []corev1.Event{
		{
			InvolvedObject: corev1.ObjectReference{Kind: "PVCExplorer", Name: "demo"},
			Type:           corev1.EventTypeNormal,
			Reason:         "Reconciled",
			Message:        "explorer reconciled",
			LastTimestamp:  metav1.NewTime(time.Now().Add(-2 * time.Minute)),
		},
		{
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "demo-agent-abc"},
			Type:           corev1.EventTypeWarning,
			Reason:         "Unhealthy",
			Message:        "readiness probe failed",
			LastTimestamp:  metav1.NewTime(time.Now().Add(-30 * time.Second)),
		},
	}

	var out bytes.Buffer
	if err := renderEvents(&out, events); err != nil {
		t.Fatalf("renderEvents: %v", err)
	}
	got := out.String()
	for _, want := range []string{
		"LAST SEEN", "TYPE", "REASON", "OBJECT", "MESSAGE",
		"2m", "Normal", "Reconciled", "pvcexplorer/demo", "explorer reconciled",
		"30s", "Warning", "Unhealthy", "pod/demo-agent-abc", "readiness probe failed",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected output to contain %q, got:\n%s", want, got)
		}
	}
}

func TestFormatEventAge(t *testing.T) {
	tests := []struct {
		name string
		time time.Time
		want string
	}{
		{"seconds", time.Now().Add(-30 * time.Second), "30s"},
		{"minutes", time.Now().Add(-5 * time.Minute), "5m"},
		{"hours", time.Now().Add(-3 * time.Hour), "3h"},
		{"days", time.Now().Add(-50 * time.Hour), "2d"},
		{"zero", time.Time{}, "-"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := corev1.Event{ObjectMeta: metav1.ObjectMeta{CreationTimestamp: metav1.NewTime(tt.time)}}
			if got := formatEventAge(event); got != tt.want {
				t.Fatalf("formatEventAge = %q, want %q", got, tt.want)
			}
		})
	}
}
