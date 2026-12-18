package kubectl_pvc_explorer

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTimeoutPersistentFlag(t *testing.T) {
	f := rootCmd.PersistentFlags().Lookup("timeout")
	if f == nil {
		t.Fatal("expected --timeout persistent flag on root command")
	}
	if f.DefValue != "0s" {
		t.Fatalf("expected default timeout 0s, got %q", f.DefValue)
	}
}

func TestKubeconfigPersistentFlag(t *testing.T) {
	f := rootCmd.PersistentFlags().Lookup("kubeconfig")
	if f == nil {
		t.Fatal("expected --kubeconfig persistent flag on root command")
	}
	if f.DefValue != "" {
		t.Fatalf("expected empty default kubeconfig, got %q", f.DefValue)
	}
}

func writeTestKubeconfig(t *testing.T, server string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "kubeconfig")
	content := `apiVersion: v1
kind: Config
clusters:
- name: test-cluster
  cluster:
    server: ` + server + `
contexts:
- name: test-context
  context:
    cluster: test-cluster
    user: test-user
current-context: test-context
users:
- name: test-user
  user: {}
`
	if err := os.WriteFile(p, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

func serverFromKubeconfig(t *testing.T, kubeconfigPath string) string {
	t.Helper()
	raw, err := newKubeConfig(kubeconfigPath).RawConfig()
	if err != nil {
		t.Fatalf("load kubeconfig: %v", err)
	}
	ctx, ok := raw.Contexts[raw.CurrentContext]
	if !ok {
		t.Fatalf("current context %q not found", raw.CurrentContext)
	}
	cluster, ok := raw.Clusters[ctx.Cluster]
	if !ok {
		t.Fatalf("cluster %q not found", ctx.Cluster)
	}
	return cluster.Server
}

func TestKubeconfigFlagPath(t *testing.T) {
	flagPath := writeTestKubeconfig(t, "https://flag.example.com")
	if got := serverFromKubeconfig(t, flagPath); got != "https://flag.example.com" {
		t.Fatalf("unexpected server: %q", got)
	}
}

func TestKubeconfigFlagOverridesEnv(t *testing.T) {
	flagPath := writeTestKubeconfig(t, "https://flag.example.com")
	envPath := writeTestKubeconfig(t, "https://env.example.com")
	t.Setenv("KUBECONFIG", envPath)

	if got := serverFromKubeconfig(t, flagPath); got != "https://flag.example.com" {
		t.Fatalf("expected flag kubeconfig to win, got %q", got)
	}
}

func TestKubeconfigEnvFallback(t *testing.T) {
	envPath := writeTestKubeconfig(t, "https://env.example.com")
	t.Setenv("KUBECONFIG", envPath)

	if got := serverFromKubeconfig(t, ""); got != "https://env.example.com" {
		t.Fatalf("expected KUBECONFIG env fallback, got %q", got)
	}
}
