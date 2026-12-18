package client

import (
	"context"
	"fmt"
	"io"
	"sort"
	"time"

	pvcv1 "github.com/pvc-explorer-operator/pvc-explorer/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type K8sClient struct {
	client.Client
	typed  kubernetes.Interface
	config *rest.Config
}

func NewK8s(cfg *rest.Config) (*K8sClient, error) {
	c, err := client.New(cfg, client.Options{Scheme: Scheme})
	if err != nil {
		return nil, fmt.Errorf("create k8s client: %w", err)
	}
	typed, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("create typed client: %w", err)
	}
	return &K8sClient{Client: c, typed: typed, config: cfg}, nil
}

func (c *K8sClient) ListExplorers(ctx context.Context, namespace string) ([]pvcv1.PVCExplorer, error) {
	var list pvcv1.PVCExplorerList
	opts := []client.ListOption{}
	if namespace != "" {
		opts = append(opts, client.InNamespace(namespace))
	}
	if err := c.List(ctx, &list, opts...); err != nil {
		return nil, fmt.Errorf("list explorers: %w", err)
	}
	return list.Items, nil
}

func (c *K8sClient) CreateExplorer(ctx context.Context, e *pvcv1.PVCExplorer) error {
	if err := c.Create(ctx, e); err != nil {
		return fmt.Errorf("create explorer %s/%s: %w", e.Namespace, e.Name, err)
	}
	return nil
}

// DeleteExplorer deletes a PVCExplorer custom resource. The controller
// garbage-collects its dependent resources.
func (c *K8sClient) DeleteExplorer(ctx context.Context, ns, name string) error {
	e := &pvcv1.PVCExplorer{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
	}
	if err := c.Delete(ctx, e); err != nil {
		return fmt.Errorf("delete explorer %s/%s: %w", ns, name, err)
	}
	return nil
}

func (c *K8sClient) GetExplorer(ctx context.Context, ns, name string) (*pvcv1.PVCExplorer, error) {
	e := &pvcv1.PVCExplorer{}
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: name}, e); err != nil {
		return nil, fmt.Errorf("get explorer %s/%s: %w", ns, name, err)
	}
	return e, nil
}

func (c *K8sClient) WakeExplorer(ctx context.Context, ns, name string) error {
	e := &pvcv1.PVCExplorer{}
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: name}, e); err != nil {
		return fmt.Errorf("get explorer %s/%s: %w", ns, name, err)
	}

	patch := client.MergeFrom(e.DeepCopy())
	e.Spec.Mode = pvcv1.ExplorerModeDeployment
	if e.Annotations == nil {
		e.Annotations = map[string]string{}
	}
	return c.Patch(ctx, e, patch)
}

func (c *K8sClient) SleepExplorer(ctx context.Context, ns, name string) error {
	e := &pvcv1.PVCExplorer{}
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: name}, e); err != nil {
		return fmt.Errorf("get explorer %s/%s: %w", ns, name, err)
	}

	patch := client.MergeFrom(e.DeepCopy())
	e.Spec.Mode = pvcv1.ExplorerModeScaledToZero
	if e.Annotations != nil {
		delete(e.Annotations, "pvcexplorer.io/idle-deadline")
	}
	return c.Patch(ctx, e, patch)
}

func (c *K8sClient) WaitRunning(ctx context.Context, ns, name string, timeout time.Duration) error {
	deadline := time.After(timeout)
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()

	for {
		select {
		case <-deadline:
			return fmt.Errorf("timeout waiting for %s/%s to reach Running phase", ns, name)
		case <-tick.C:
			e, err := c.GetExplorer(ctx, ns, name)
			if err != nil {
				continue
			}
			switch e.Status.Phase {
			case pvcv1.ExplorerPhaseRunning:
				return nil
			case pvcv1.ExplorerPhaseFailed:
				return fmt.Errorf("explorer %s/%s entered Failed phase", ns, name)
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (c *K8sClient) GetAgentToken(ctx context.Context, ns, name string) (string, error) {
	secret := &corev1.Secret{}
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: name + "-agent-token"}, secret); err != nil {
		return "", fmt.Errorf("get agent token secret: %w", err)
	}
	token, ok := secret.Data["token"]
	if !ok {
		return "", fmt.Errorf("secret %s/%s has no 'token' key", ns, name+"-agent-token")
	}
	return string(token), nil
}

func (c *K8sClient) GetAgentPodName(ctx context.Context, ns, name string) (string, error) {
	pods, err := c.typed.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{
		LabelSelector: "app=" + name,
	})
	if err != nil {
		return "", fmt.Errorf("list agent pods: %w", err)
	}
	for _, pod := range pods.Items {
		if pod.Status.Phase == corev1.PodRunning {
			return pod.Name, nil
		}
	}
	return "", fmt.Errorf("no running agent pod found for %s/%s", ns, name)
}

// RestartAgent deletes the running agent pod so the controller recreates it.
// It returns the name of the deleted pod.
func (c *K8sClient) RestartAgent(ctx context.Context, ns, name string) (string, error) {
	podName, err := c.GetAgentPodName(ctx, ns, name)
	if err != nil {
		return "", err
	}
	if err := c.typed.CoreV1().Pods(ns).Delete(ctx, podName, metav1.DeleteOptions{}); err != nil {
		return "", fmt.Errorf("delete agent pod %s: %w", podName, err)
	}
	return podName, nil
}

// ListExplorerEvents returns events for the PVCExplorer and its agent pods,
// ordered oldest first.
func (c *K8sClient) ListExplorerEvents(ctx context.Context, ns, name string) ([]corev1.Event, error) {
	pods, err := c.typed.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{
		LabelSelector: "app=" + name,
	})
	if err != nil {
		return nil, fmt.Errorf("list agent pods: %w", err)
	}
	podNames := make(map[string]struct{}, len(pods.Items))
	for _, pod := range pods.Items {
		podNames[pod.Name] = struct{}{}
	}

	events, err := c.typed.CoreV1().Events(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}

	filtered := make([]corev1.Event, 0)
	for _, event := range events.Items {
		switch event.InvolvedObject.Kind {
		case "PVCExplorer":
			if event.InvolvedObject.Name == name {
				filtered = append(filtered, event)
			}
		case "Pod":
			if _, ok := podNames[event.InvolvedObject.Name]; ok {
				filtered = append(filtered, event)
			}
		}
	}

	sort.SliceStable(filtered, func(i, j int) bool {
		return EventTimestamp(filtered[i]).Before(EventTimestamp(filtered[j]))
	})
	return filtered, nil
}

// EventTimestamp returns the best available timestamp for a Kubernetes event.
func EventTimestamp(event corev1.Event) time.Time {
	if !event.LastTimestamp.IsZero() {
		return event.LastTimestamp.Time
	}
	if !event.EventTime.IsZero() {
		return event.EventTime.Time
	}
	return event.CreationTimestamp.Time
}

type AgentLogsOptions struct {
	Follow     bool
	Timestamps bool
	TailLines  *int64
}

func (c *K8sClient) StreamAgentLogs(ctx context.Context, ns, name string, opts AgentLogsOptions, out io.Writer) error {
	podName, err := c.GetAgentPodName(ctx, ns, name)
	if err != nil {
		return err
	}

	podOpts := &corev1.PodLogOptions{
		Container:  "agent",
		Follow:     opts.Follow,
		Timestamps: opts.Timestamps,
		TailLines:  opts.TailLines,
	}
	stream, err := c.typed.CoreV1().Pods(ns).GetLogs(podName, podOpts).Stream(ctx)
	if err != nil {
		return fmt.Errorf("get agent logs: %w", err)
	}
	defer stream.Close()

	if _, err := io.Copy(out, stream); err != nil {
		return fmt.Errorf("stream agent logs: %w", err)
	}
	return nil
}

type ExecOptions struct {
	Container         string
	Command           []string
	Stdin             io.Reader
	Stdout            io.Writer
	Stderr            io.Writer
	TTY               bool
	TerminalSizeQueue remotecommand.TerminalSizeQueue
}

func (c *K8sClient) ExecInAgent(ctx context.Context, ns, name string, opts ExecOptions) error {
	podName, err := c.GetAgentPodName(ctx, ns, name)
	if err != nil {
		return err
	}

	req := c.typed.CoreV1().RESTClient().Post().
		Resource("pods").
		Name(podName).
		Namespace(ns).
		SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: opts.Container,
			Command:   opts.Command,
			Stdin:     opts.Stdin != nil,
			Stdout:    opts.Stdout != nil,
			Stderr:    opts.Stderr != nil,
			TTY:       opts.TTY,
		}, clientgoscheme.ParameterCodec)

	executor, err := remotecommand.NewSPDYExecutor(c.config, "POST", req.URL())
	if err != nil {
		return fmt.Errorf("create executor: %w", err)
	}

	return executor.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdin:             opts.Stdin,
		Stdout:            opts.Stdout,
		Stderr:            opts.Stderr,
		Tty:               opts.TTY,
		TerminalSizeQueue: opts.TerminalSizeQueue,
	})
}
