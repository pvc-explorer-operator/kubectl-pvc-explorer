//go:build integration

package commands

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	pvcv1 "github.com/pvc-explorer-operator/pvc-explorer/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
)

// integrationAgent is an in-memory stand-in for the agent HTTP API used by the
// command workflow integration test.
type integrationAgent struct {
	mu    sync.Mutex
	files map[string][]byte
	dirs  map[string]bool
}

func newIntegrationAgent() *integrationAgent {
	return &integrationAgent{
		files: map[string][]byte{
			"/data/existing.txt": []byte("hello"),
		},
		dirs: map[string]bool{"/": true, "/data": true},
	}
}

func (a *integrationAgent) ListFiles(_ context.Context, p string) (*client.ListResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.dirs[p] {
		return nil, fmt.Errorf("directory not found: %s", p)
	}
	resp := &client.ListResponse{Path: p}
	for name, data := range a.files {
		if path.Dir(name) == p {
			resp.Entries = append(resp.Entries, client.FileEntry{
				Name:    path.Base(name),
				Size:    int64(len(data)),
				ModTime: time.Unix(1700000000, 0).UTC().Format(time.RFC3339),
				Mode:    "file",
			})
		}
	}
	for dir := range a.dirs {
		if dir != "/" && path.Dir(dir) == p {
			resp.Entries = append(resp.Entries, client.FileEntry{
				Name:    path.Base(dir),
				IsDir:   true,
				ModTime: time.Unix(1700000000, 0).UTC().Format(time.RFC3339),
				Mode:    "dir",
			})
		}
	}
	sort.Slice(resp.Entries, func(i, j int) bool { return resp.Entries[i].Name < resp.Entries[j].Name })
	return resp, nil
}

func (a *integrationAgent) UploadStream(_ context.Context, dir, filename string, r io.Reader) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	full := path.Join(dir, filename)
	a.dirs[path.Dir(full)] = true
	a.files[full] = data
	return nil
}

func (a *integrationAgent) UploadFile(ctx context.Context, dir, localPath string) error {
	f, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return a.UploadStream(ctx, dir, filepath.Base(localPath), f)
}

func (a *integrationAgent) DownloadFile(_ context.Context, p string) ([]byte, string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	data, ok := a.files[p]
	if !ok {
		return nil, "", fmt.Errorf("not found: %s", p)
	}
	return append([]byte(nil), data...), filepath.Base(p), nil
}

func (a *integrationAgent) DownloadStream(ctx context.Context, p string) (io.ReadCloser, string, error) {
	data, name, err := a.DownloadFile(ctx, p)
	if err != nil {
		return nil, "", err
	}
	return io.NopCloser(bytes.NewReader(data)), name, nil
}

func (a *integrationAgent) Mkdir(_ context.Context, p string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dirs[p] = true
	return nil
}

func (a *integrationAgent) Close() {}

func requireEnvtest(t *testing.T) {
	t.Helper()
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		if _, err := os.Stat("/usr/local/kubebuilder/bin"); err != nil {
			t.Skip("envtest binaries not available: set KUBEBUILDER_ASSETS (see `setup-envtest use -p path`)")
		}
	}
}

func TestIntegrationCommandWorkflow(t *testing.T) {
	requireEnvtest(t)

	env := &envtest.Environment{
		CRDDirectoryPaths:     []string{filepath.Join("testdata", "crds")},
		ErrorIfCRDPathMissing: true,
	}
	cfg, err := env.Start()
	if err != nil {
		t.Fatalf("start envtest: %v", err)
	}
	defer func() {
		if err := env.Stop(); err != nil {
			t.Errorf("stop envtest: %v", err)
		}
	}()

	k8s, err := client.NewK8s(cfg)
	if err != nil {
		t.Fatalf("new k8s client: %v", err)
	}
	getK8s := func() (*client.K8sClient, error) { return k8s, nil }
	ctx := context.Background()
	if err := k8s.CreateExplorer(ctx, &pvcv1.PVCExplorer{
		ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "default"},
		Spec:       pvcv1.PVCExplorerSpec{PVCName: "data", Mode: pvcv1.ExplorerModeScaledToZero},
	}); err != nil {
		t.Fatalf("create explorer: %v", err)
	}

	// 1. wake
	var out bytes.Buffer
	wakeCmd := NewWakeCmd(getK8s)
	wakeCmd.SetOut(&out)
	wakeCmd.SetArgs([]string{"demo", "--wait=0"})
	if err := wakeCmd.Execute(); err != nil {
		t.Fatalf("wake: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "waking signal sent") {
		t.Fatalf("unexpected wake output: %q", out.String())
	}
	var got pvcv1.PVCExplorer
	if err := k8s.Get(ctx, types.NamespacedName{Namespace: "default", Name: "demo"}, &got); err != nil {
		t.Fatalf("get explorer after wake: %v", err)
	}
	if got.Spec.Mode != pvcv1.ExplorerModeDeployment {
		t.Fatalf("mode after wake = %q, want Deployment", got.Spec.Mode)
	}

	// 2. cp upload local file to the remote explorer
	agent := newIntegrationAgent()
	cpFactory := func(context.Context, string, string) (cpAgent, error) { return agent, nil }
	localFile := filepath.Join(t.TempDir(), "upload.txt")
	if err := os.WriteFile(localFile, []byte("integration payload"), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	cpCmd := newCpCmd(getK8s, cpFactory)
	cpCmd.SetOut(&out)
	cpCmd.SetArgs([]string{localFile, "demo:/data/"})
	if err := cpCmd.Execute(); err != nil {
		t.Fatalf("cp upload: %v\n%s", err, out.String())
	}
	agent.mu.Lock()
	uploaded := string(agent.files["/data/upload.txt"])
	agent.mu.Unlock()
	if uploaded != "integration payload" {
		t.Fatalf("uploaded payload = %q", uploaded)
	}

	// 2b. cp download remote file to local
	downloadPath := filepath.Join(t.TempDir(), "download.txt")
	out.Reset()
	cpCmd = newCpCmd(getK8s, cpFactory)
	cpCmd.SetOut(&out)
	cpCmd.SetArgs([]string{"demo:/data/upload.txt", downloadPath})
	if err := cpCmd.Execute(); err != nil {
		t.Fatalf("cp download: %v\n%s", err, out.String())
	}
	data, err := os.ReadFile(downloadPath)
	if err != nil || string(data) != "integration payload" {
		t.Fatalf("downloaded = %q, err=%v", data, err)
	}

	// 3. ls lists the uploaded file
	lsFactory := func(_ context.Context, _ *client.K8sClient, _ string, _ string) (lsAgent, error) {
		return agent, nil
	}
	out.Reset()
	lsCmd := newLsCmd(getK8s, lsFactory)
	lsCmd.SetOut(&out)
	lsCmd.SetArgs([]string{"demo", "/data"})
	if err := lsCmd.Execute(); err != nil {
		t.Fatalf("ls: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "existing.txt") || !strings.Contains(out.String(), "upload.txt") {
		t.Fatalf("ls output missing files:\n%s", out.String())
	}

	// 4. sleep
	out.Reset()
	sleepCmd := NewSleepCmd(getK8s)
	sleepCmd.SetOut(&out)
	sleepCmd.SetArgs([]string{"demo"})
	if err := sleepCmd.Execute(); err != nil {
		t.Fatalf("sleep: %v\n%s", err, out.String())
	}
	if strings.TrimSpace(out.String()) != "Sleeping default/demo... done" {
		t.Fatalf("unexpected sleep output: %q", out.String())
	}
	if err := k8s.Get(ctx, types.NamespacedName{Namespace: "default", Name: "demo"}, &got); err != nil {
		t.Fatalf("get explorer after sleep: %v", err)
	}
	if got.Spec.Mode != pvcv1.ExplorerModeScaledToZero {
		t.Fatalf("mode after sleep = %q, want ScaledToZero", got.Spec.Mode)
	}
}
