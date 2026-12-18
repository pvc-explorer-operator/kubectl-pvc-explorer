package client

import (
	"bytes"
	"context"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestStreamAgentLogs(t *testing.T) {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "demo-agent-abc",
			Namespace: "demo",
			Labels:    map[string]string{"app": "demo"},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
	fakeClient := fake.NewSimpleClientset(pod)
	c := &K8sClient{typed: fakeClient}

	var out bytes.Buffer
	err := c.StreamAgentLogs(context.Background(), "demo", "demo", AgentLogsOptions{Follow: true}, &out)
	if err != nil {
		t.Fatalf("StreamAgentLogs: %v", err)
	}
	if !strings.Contains(out.String(), "fake logs") {
		t.Fatalf("unexpected log output: %q", out.String())
	}

	var logAction k8stesting.Action
	for _, a := range fakeClient.Actions() {
		if a.GetVerb() == "get" && a.GetSubresource() == "log" {
			logAction = a
			break
		}
	}
	if logAction == nil {
		t.Fatal("expected pod logs get action")
	}
	if logAction.GetNamespace() != "demo" {
		t.Fatalf("unexpected namespace: %q", logAction.GetNamespace())
	}
	generic, ok := logAction.(k8stesting.GenericAction)
	if !ok {
		t.Fatalf("expected GenericAction, got %T", logAction)
	}
	podOpts, ok := generic.GetValue().(*corev1.PodLogOptions)
	if !ok {
		t.Fatalf("expected PodLogOptions, got %T", generic.GetValue())
	}
	if podOpts.Container != "agent" || !podOpts.Follow {
		t.Fatalf("unexpected pod log options: %+v", podOpts)
	}
}

func TestStreamAgentLogsNoRunningPod(t *testing.T) {
	fakeClient := fake.NewSimpleClientset(&corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "demo-agent-abc",
			Namespace: "demo",
			Labels:    map[string]string{"app": "demo"},
		},
		Status: corev1.PodStatus{Phase: corev1.PodPending},
	})
	c := &K8sClient{typed: fakeClient}

	var out bytes.Buffer
	if err := c.StreamAgentLogs(context.Background(), "demo", "demo", AgentLogsOptions{}, &out); err == nil {
		t.Fatal("expected error when no running agent pod exists")
	}
	if out.Len() != 0 {
		t.Fatalf("expected no output, got %q", out.String())
	}
}

func TestRestartAgent(t *testing.T) {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "demo-agent-abc",
			Namespace: "demo",
			Labels:    map[string]string{"app": "demo"},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
	fakeClient := fake.NewSimpleClientset(pod)
	c := &K8sClient{typed: fakeClient}

	podName, err := c.RestartAgent(context.Background(), "demo", "demo")
	if err != nil {
		t.Fatalf("RestartAgent: %v", err)
	}
	if podName != "demo-agent-abc" {
		t.Fatalf("unexpected pod name: %q", podName)
	}
	if _, err := fakeClient.CoreV1().Pods("demo").Get(context.Background(), podName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected pod to be deleted, got %v", err)
	}
}

func TestRestartAgentNoRunningPod(t *testing.T) {
	fakeClient := fake.NewSimpleClientset(&corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "demo-agent-abc",
			Namespace: "demo",
			Labels:    map[string]string{"app": "demo"},
		},
		Status: corev1.PodStatus{Phase: corev1.PodPending},
	})
	c := &K8sClient{typed: fakeClient}

	if _, err := c.RestartAgent(context.Background(), "demo", "demo"); err == nil {
		t.Fatal("expected error when no running agent pod exists")
	}
}
