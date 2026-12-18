package client

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	pvcv1 "github.com/pvc-explorer-operator/pvc-explorer/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
	crfake "sigs.k8s.io/controller-runtime/pkg/client/fake"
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

func TestListExplorerEvents(t *testing.T) {
	now := time.Now()
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "demo-agent-abc",
			Namespace: "demo",
			Labels:    map[string]string{"app": "demo"},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
	explorerEvent := &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Name: "explorer-event", Namespace: "demo"},
		InvolvedObject: corev1.ObjectReference{Kind: "PVCExplorer", Name: "demo", Namespace: "demo"},
		Reason:         "Reconciled",
		Type:           corev1.EventTypeNormal,
		LastTimestamp:  metav1.NewTime(now.Add(-time.Minute)),
	}
	podEvent := &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Name: "pod-event", Namespace: "demo"},
		InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "demo-agent-abc", Namespace: "demo"},
		Reason:         "Started",
		Type:           corev1.EventTypeNormal,
		LastTimestamp:  metav1.NewTime(now.Add(-2 * time.Minute)),
	}
	otherExplorerEvent := &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Name: "other-explorer-event", Namespace: "demo"},
		InvolvedObject: corev1.ObjectReference{Kind: "PVCExplorer", Name: "other", Namespace: "demo"},
	}
	otherPodEvent := &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Name: "other-pod-event", Namespace: "demo"},
		InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "other-agent-abc", Namespace: "demo"},
	}
	otherKindEvent := &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Name: "deployment-event", Namespace: "demo"},
		InvolvedObject: corev1.ObjectReference{Kind: "Deployment", Name: "demo"},
	}
	otherNamespaceEvent := &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Name: "namespace-event", Namespace: "other"},
		InvolvedObject: corev1.ObjectReference{Kind: "PVCExplorer", Name: "demo", Namespace: "other"},
	}

	fakeClient := fake.NewSimpleClientset(
		pod, explorerEvent, podEvent, otherExplorerEvent, otherPodEvent, otherKindEvent, otherNamespaceEvent,
	)
	c := &K8sClient{typed: fakeClient}

	events, err := c.ListExplorerEvents(context.Background(), "demo", "demo")
	if err != nil {
		t.Fatalf("ListExplorerEvents: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d: %+v", len(events), events)
	}
	if events[0].Name != "pod-event" || events[1].Name != "explorer-event" {
		t.Fatalf("expected oldest first, got %q then %q", events[0].Name, events[1].Name)
	}
}

func TestListExplorerEventsExplorerOnly(t *testing.T) {
	explorerEvent := &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Name: "explorer-event", Namespace: "demo"},
		InvolvedObject: corev1.ObjectReference{Kind: "PVCExplorer", Name: "demo", Namespace: "demo"},
		LastTimestamp:  metav1.NewTime(time.Now()),
	}
	fakeClient := fake.NewSimpleClientset(explorerEvent)
	c := &K8sClient{typed: fakeClient}

	events, err := c.ListExplorerEvents(context.Background(), "demo", "demo")
	if err != nil {
		t.Fatalf("ListExplorerEvents: %v", err)
	}
	if len(events) != 1 || events[0].Name != "explorer-event" {
		t.Fatalf("unexpected events: %+v", events)
	}
}

func TestDeleteExplorer(t *testing.T) {
	explorer := &pvcv1.PVCExplorer{
		ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "demo"},
	}
	fakeClient := crfake.NewClientBuilder().WithScheme(Scheme).WithObjects(explorer).Build()
	c := &K8sClient{Client: fakeClient}

	if err := c.DeleteExplorer(context.Background(), "demo", "demo"); err != nil {
		t.Fatalf("DeleteExplorer: %v", err)
	}
	err := fakeClient.Get(context.Background(), types.NamespacedName{Namespace: "demo", Name: "demo"}, &pvcv1.PVCExplorer{})
	if !apierrors.IsNotFound(err) {
		t.Fatalf("expected explorer to be deleted, got %v", err)
	}
}

func TestDeleteExplorerNotFound(t *testing.T) {
	fakeClient := crfake.NewClientBuilder().WithScheme(Scheme).Build()
	c := &K8sClient{Client: fakeClient}

	if err := c.DeleteExplorer(context.Background(), "demo", "missing"); err == nil {
		t.Fatal("expected error when explorer does not exist")
	}
}
