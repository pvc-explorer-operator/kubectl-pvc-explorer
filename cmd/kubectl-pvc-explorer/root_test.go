package kubectl_pvc_explorer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/config"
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

func TestContextPersistentFlag(t *testing.T) {
	f := rootCmd.PersistentFlags().Lookup("context")
	if f == nil {
		t.Fatal("expected --context persistent flag on root command")
	}
	if f.DefValue != "" {
		t.Fatalf("expected empty default context, got %q", f.DefValue)
	}
}

func TestConfigPersistentFlag(t *testing.T) {
	f := rootCmd.PersistentFlags().Lookup("config")
	if f == nil {
		t.Fatal("expected --config persistent flag on root command")
	}
	if f.DefValue != "" {
		t.Fatalf("expected empty default config path, got %q", f.DefValue)
	}
}

func writeTestMultiContextKubeconfig(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "kubeconfig")
	content := `apiVersion: v1
kind: Config
clusters:
- name: cluster-one
  cluster:
    server: https://one.example.com
- name: cluster-two
  cluster:
    server: https://two.example.com
contexts:
- name: context-one
  context:
    cluster: cluster-one
    user: user-one
- name: context-two
  context:
    cluster: cluster-two
    user: user-two
current-context: context-one
users:
- name: user-one
  user: {}
- name: user-two
  user: {}
`
	if err := os.WriteFile(p, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

func serverFromKubeconfig(t *testing.T, kubeconfigPath, contextName string) string {
	t.Helper()
	restCfg, err := newKubeConfig(kubeconfigPath, contextName).ClientConfig()
	if err != nil {
		t.Fatalf("load kubeconfig: %v", err)
	}
	return restCfg.Host
}

func TestKubeconfigFlagPath(t *testing.T) {
	flagPath := writeTestKubeconfig(t, "https://flag.example.com")
	if got := serverFromKubeconfig(t, flagPath, ""); got != "https://flag.example.com" {
		t.Fatalf("unexpected server: %q", got)
	}
}

func TestKubeconfigFlagOverridesEnv(t *testing.T) {
	flagPath := writeTestKubeconfig(t, "https://flag.example.com")
	envPath := writeTestKubeconfig(t, "https://env.example.com")
	t.Setenv("KUBECONFIG", envPath)

	if got := serverFromKubeconfig(t, flagPath, ""); got != "https://flag.example.com" {
		t.Fatalf("expected flag kubeconfig to win, got %q", got)
	}
}

func TestKubeconfigEnvFallback(t *testing.T) {
	envPath := writeTestKubeconfig(t, "https://env.example.com")
	t.Setenv("KUBECONFIG", envPath)

	if got := serverFromKubeconfig(t, "", ""); got != "https://env.example.com" {
		t.Fatalf("expected KUBECONFIG env fallback, got %q", got)
	}
}

func TestContextOverridesCurrentContext(t *testing.T) {
	kubeconfigPath := writeTestMultiContextKubeconfig(t)

	if got := serverFromKubeconfig(t, kubeconfigPath, ""); got != "https://one.example.com" {
		t.Fatalf("expected default current context, got %q", got)
	}
	if got := serverFromKubeconfig(t, kubeconfigPath, "context-two"); got != "https://two.example.com" {
		t.Fatalf("expected --context override, got %q", got)
	}
}

func TestContextAndKubeconfigTogether(t *testing.T) {
	flagPath := writeTestMultiContextKubeconfig(t)
	envPath := writeTestKubeconfig(t, "https://env.example.com")
	t.Setenv("KUBECONFIG", envPath)

	if got := serverFromKubeconfig(t, flagPath, "context-two"); got != "https://two.example.com" {
		t.Fatalf("expected --kubeconfig and --context together, got %q", got)
	}
}

func TestConfigKubeconfigOverridesEnv(t *testing.T) {
	cfgPath := writeTestKubeconfig(t, "https://config.example.com")
	envPath := writeTestKubeconfig(t, "https://env.example.com")
	t.Setenv("KUBECONFIG", envPath)

	resolved := resolveKubeconfigPath("", &config.Config{Kubeconfig: cfgPath})
	if got := serverFromKubeconfig(t, resolved, ""); got != "https://config.example.com" {
		t.Fatalf("expected config kubeconfig to override env, got %q", got)
	}
}

func TestFlagKubeconfigOverridesConfig(t *testing.T) {
	flagPath := writeTestKubeconfig(t, "https://flag.example.com")
	cfgPath := writeTestKubeconfig(t, "https://config.example.com")

	resolved := resolveKubeconfigPath(flagPath, &config.Config{Kubeconfig: cfgPath})
	if got := serverFromKubeconfig(t, resolved, ""); got != "https://flag.example.com" {
		t.Fatalf("expected flag kubeconfig to override config, got %q", got)
	}
}

func TestConfigContextUsedWhenFlagUnset(t *testing.T) {
	kubeconfigPath := writeTestMultiContextKubeconfig(t)
	cfg := &config.Config{Kubeconfig: kubeconfigPath, Context: "context-two"}

	if got := resolveContextName("", cfg); got != "context-two" {
		t.Fatalf("expected config context, got %q", got)
	}
	if got := resolveContextName("context-one", cfg); got != "context-one" {
		t.Fatalf("expected flag context to win, got %q", got)
	}
}

func TestRetriesPersistentFlag(t *testing.T) {
	f := rootCmd.PersistentFlags().Lookup("retries")
	if f == nil {
		t.Fatal("expected --retries persistent flag on root command")
	}
	if f.DefValue != "0" {
		t.Fatalf("expected default retries 0 (config/default fallback), got %q", f.DefValue)
	}
}

func TestVerboseAndDebugPersistentFlags(t *testing.T) {
	for _, name := range []string{"verbose", "debug"} {
		f := rootCmd.PersistentFlags().Lookup(name)
		if f == nil {
			t.Fatalf("expected --%s persistent flag on root command", name)
		}
		if f.DefValue != "false" {
			t.Fatalf("expected --%s default false, got %q", name, f.DefValue)
		}
	}
}

func TestResolveVerbose(t *testing.T) {
	if resolveVerbose(&config.Config{}, false, false) {
		t.Fatal("expected verbose disabled by default")
	}
	if !resolveVerbose(&config.Config{Verbose: true}, false, false) {
		t.Fatal("expected config verbose to enable logging")
	}
	if !resolveVerbose(&config.Config{}, true, false) {
		t.Fatal("expected --verbose to enable logging")
	}
	if !resolveVerbose(&config.Config{}, false, true) {
		t.Fatal("expected --debug to enable logging")
	}
}

func TestNoUpdateCheckPersistentFlag(t *testing.T) {
	f := rootCmd.PersistentFlags().Lookup("no-update-check")
	if f == nil {
		t.Fatal("expected --no-update-check persistent flag on root command")
	}
	if f.DefValue != "false" {
		t.Fatalf("expected --no-update-check default false, got %q", f.DefValue)
	}
}

func TestResolveUpdateCheck(t *testing.T) {
	disabled := false
	if !resolveUpdateCheck(&config.Config{}, false) {
		t.Fatal("expected update check enabled by default")
	}
	if resolveUpdateCheck(&config.Config{}, true) {
		t.Fatal("expected --no-update-check to disable updates")
	}
	if resolveUpdateCheck(&config.Config{UpdateCheck: &disabled}, false) {
		t.Fatal("expected config updateCheck=false to disable updates")
	}
}
