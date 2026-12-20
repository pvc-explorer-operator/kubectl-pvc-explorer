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
	typed      kubernetes.Interface
	config     *rest.Config
	retries    int
	retryDelay time.Duration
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
	var items []pvcv1.PVCExplorer
	err := c.retry(ctx, func() error {
		var list pvcv1.PVCExplorerList
		opts := []client.ListOption{}
		if namespace != "" {
			opts = append(opts, client.InNamespace(namespace))
		}
		if err := c.List(ctx, &list, opts...); err != nil {
			return err
		}
		items = list.Items
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list explorers: %w", err)
	}
	return items, nil
}

// ScopeLabelKey is the label linking a PVCExplorer to its owning scope.
const ScopeLabelKey = "pvcexplorer.io/scope"

func (c *K8sClient) ListScopes(ctx context.Context) ([]pvcv1.PVCExplorerScope, error) {
	var items []pvcv1.PVCExplorerScope
	err := c.retry(ctx, func() error {
		var list pvcv1.PVCExplorerScopeList
		if err := c.List(ctx, &list); err != nil {
			return err
		}
		items = list.Items
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list scopes: %w", err)
	}
	return items, nil
}

func (c *K8sClient) GetScope(ctx context.Context, name string) (*pvcv1.PVCExplorerScope, error) {
	var out pvcv1.PVCExplorerScope
	err := c.retry(ctx, func() error {
		out = pvcv1.PVCExplorerScope{}
		return c.Get(ctx, types.NamespacedName{Name: name}, &out)
	})
	if err != nil {
		return nil, fmt.Errorf("get scope %s: %w", name, err)
	}
	return &out, nil
}

// ListScopeExplorers lists all PVCExplorers across namespaces owned by scope.
func (c *K8sClient) ListScopeExplorers(ctx context.Context, scope string) ([]pvcv1.PVCExplorer, error) {
	var items []pvcv1.PVCExplorer
	err := c.retry(ctx, func() error {
		var list pvcv1.PVCExplorerList
		if err := c.List(ctx, &list, client.MatchingLabels{ScopeLabelKey: scope}); err != nil {
			return err
		}
		items = list.Items
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list explorers for scope %s: %w", scope, err)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Namespace != items[j].Namespace {
			return items[i].Namespace < items[j].Namespace
		}
		return items[i].Name < items[j].Name
	})
	return items, nil
}

func (c *K8sClient) CreateExplorer(ctx context.Context, e *pvcv1.PVCExplorer) error {
	err := c.retry(ctx, func() error {
		return c.Create(ctx, e)
	})
	if err != nil {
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
	err := c.retry(ctx, func() error {
		return c.Delete(ctx, e)
	})
	if err != nil {
		return fmt.Errorf("delete explorer %s/%s: %w", ns, name, err)
	}
	return nil
}

func (c *K8sClient) GetExplorer(ctx context.Context, ns, name string) (*pvcv1.PVCExplorer, error) {
	var out pvcv1.PVCExplorer
	err := c.retry(ctx, func() error {
		out = pvcv1.PVCExplorer{}
		return c.Get(ctx, types.NamespacedName{Namespace: ns, Name: name}, &out)
	})
	if err != nil {
		return nil, fmt.Errorf("get explorer %s/%s: %w", ns, name, err)
	}
	return &out, nil
}

func (c *K8sClient) WakeExplorer(ctx context.Context, ns, name string) error {
	return c.retry(ctx, func() error {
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
	})
}

func (c *K8sClient) SleepExplorer(ctx context.Context, ns, name string) error {
	return c.retry(ctx, func() error {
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
	})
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
	var secret corev1.Secret
	err := c.retry(ctx, func() error {
		secret = corev1.Secret{}
		return c.Get(ctx, types.NamespacedName{Namespace: ns, Name: name + "-agent-token"}, &secret)
	})
	if err != nil {
		return "", fmt.Errorf("get agent token secret: %w", err)
	}
	token, ok := secret.Data["token"]
	if !ok {
		return "", fmt.Errorf("secret %s/%s has no 'token' key", ns, name+"-agent-token")
	}
	return string(token), nil
}

func (c *K8sClient) GetAgentPodName(ctx context.Context, ns, name string) (string, error) {
	var podName string
	err := c.retry(ctx, func() error {
		podName = ""
		pods, err := c.typed.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{
			LabelSelector: "app=" + name,
		})
		if err != nil {
			return fmt.Errorf("list agent pods: %w", err)
		}
		for _, pod := range pods.Items {
			if pod.Status.Phase == corev1.PodRunning {
				podName = pod.Name
				return nil
			}
		}
		return fmt.Errorf("no running agent pod found for %s/%s", ns, name)
	})
	if err != nil {
		return "", err
	}
	return podName, nil
}

// RestartAgent deletes the running agent pod so the controller recreates it.
// It returns the name of the deleted pod.
func (c *K8sClient) RestartAgent(ctx context.Context, ns, name string) (string, error) {
	podName, err := c.GetAgentPodName(ctx, ns, name)
	if err != nil {
		return "", err
	}
	if err := c.retry(ctx, func() error {
		return c.typed.CoreV1().Pods(ns).Delete(ctx, podName, metav1.DeleteOptions{})
	}); err != nil {
		return "", fmt.Errorf("delete agent pod %s: %w", podName, err)
	}
	return podName, nil
}

// ListExplorerEvents returns events for the PVCExplorer and its agent pods,
// ordered oldest first.
func (c *K8sClient) ListExplorerEvents(ctx context.Context, ns, name string) ([]corev1.Event, error) {
	var pods *corev1.PodList
	err := c.retry(ctx, func() error {
		pods = nil
		var err error
		pods, err = c.typed.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{
			LabelSelector: "app=" + name,
		})
		if err != nil {
			return fmt.Errorf("list agent pods: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	podNames := make(map[string]struct{}, len(pods.Items))
	for _, pod := range pods.Items {
		podNames[pod.Name] = struct{}{}
	}

	var events *corev1.EventList
	err = c.retry(ctx, func() error {
		events = nil
		var err error
		events, err = c.typed.CoreV1().Events(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			return fmt.Errorf("list events: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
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
	defer func() { _ = stream.Close() }()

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
