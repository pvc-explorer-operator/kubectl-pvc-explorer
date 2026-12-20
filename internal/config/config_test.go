package config

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeConfig(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadFile(t *testing.T) {
	dir := t.TempDir()
	p := writeConfig(t, dir, "config.yaml", `namespace: demo
kubeconfig: /tmp/kubeconfig
context: staging
timeout: 45s
retries: 4
verbose: true
`)
	cfg, err := LoadFile(p)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if cfg.Namespace != "demo" || cfg.Kubeconfig != "/tmp/kubeconfig" ||
		cfg.Context != "staging" || cfg.Timeout != "45s" || cfg.Retries != 4 || !cfg.Verbose {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestLoadFlagOverridesEnv(t *testing.T) {
	dir := t.TempDir()
	flagPath := writeConfig(t, dir, "flag.yaml", "namespace: from-flag\n")
	envPath := writeConfig(t, dir, "env.yaml", "namespace: from-env\n")
	t.Setenv(EnvConfigPath, envPath)

	cfg, err := Load(flagPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Namespace != "from-flag" {
		t.Fatalf("expected flag config, got %q", cfg.Namespace)
	}
}

func TestLoadEnv(t *testing.T) {
	dir := t.TempDir()
	envPath := writeConfig(t, dir, "env.yaml", "namespace: from-env\n")
	t.Setenv(EnvConfigPath, envPath)

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Namespace != "from-env" {
		t.Fatalf("expected env config, got %q", cfg.Namespace)
	}
}

func TestLoadDefaultHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(EnvConfigPath, "")
	writeConfig(t, home, DefaultFileName, "namespace: from-home\n")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Namespace != "from-home" {
		t.Fatalf("expected home config, got %q", cfg.Namespace)
	}
}

func TestLoadMissingDefaultConfig(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(EnvConfigPath, "")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("expected missing default config to be ignored: %v", err)
	}
	if cfg.Namespace != "" {
		t.Fatalf("expected empty config, got %+v", cfg)
	}
}

func TestLoadMissingExplicitConfig(t *testing.T) {
	t.Setenv(EnvConfigPath, "")
	if _, err := Load(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Fatal("expected error for missing explicit config file")
	}
}

func TestParseTimeout(t *testing.T) {
	cfg := &Config{Timeout: "30s"}
	d, err := cfg.ParseTimeout()
	if err != nil || d != 30*time.Second {
		t.Fatalf("ParseTimeout = %v, %v", d, err)
	}
	d, err = (&Config{}).ParseTimeout()
	if err != nil || d != 0 {
		t.Fatalf("empty ParseTimeout = %v, %v", d, err)
	}
	for _, bad := range []string{"abc", "-5s"} {
		if _, err := (&Config{Timeout: bad}).ParseTimeout(); err == nil {
			t.Fatalf("expected error for timeout %q", bad)
		}
	}
}

func TestLoadInvalidYAML(t *testing.T) {
	dir := t.TempDir()
	p := writeConfig(t, dir, "bad.yaml", "namespace: [unterminated\n")
	if _, err := Load(p); err == nil || !strings.Contains(err.Error(), "parse config") {
		t.Fatalf("expected parse error, got %v", err)
	}
}

func TestContextHelpers(t *testing.T) {
	if cfg := FromContext(context.TODO()); cfg == nil || cfg.Namespace != "" {
		t.Fatalf("expected empty config from nil context, got %+v", cfg)
	}
	if cfg := FromContext(context.Background()); cfg == nil || cfg.Namespace != "" {
		t.Fatalf("expected empty config from background, got %+v", cfg)
	}
	ctx := WithContext(context.Background(), &Config{Namespace: "demo"})
	if cfg := FromContext(ctx); cfg.Namespace != "demo" {
		t.Fatalf("expected stored config, got %+v", cfg)
	}
}

func TestParseRetries(t *testing.T) {
	n, err := (&Config{}).ParseRetries()
	if err != nil || n != DefaultRetries {
		t.Fatalf("default ParseRetries = %d, %v", n, err)
	}
	n, err = (&Config{Retries: 5}).ParseRetries()
	if err != nil || n != 5 {
		t.Fatalf("ParseRetries(5) = %d, %v", n, err)
	}
	if _, err := (&Config{Retries: -1}).ParseRetries(); err == nil {
		t.Fatal("expected error for negative retries")
	}
}

func TestUpdateCheckEnabled(t *testing.T) {
	if !(&Config{}).UpdateCheckEnabled() {
		t.Fatal("expected update checks enabled by default")
	}
	f := false
	if (&Config{UpdateCheck: &f}).UpdateCheckEnabled() {
		t.Fatal("expected update checks disabled by config")
	}
	tr := true
	if !(&Config{UpdateCheck: &tr}).UpdateCheckEnabled() {
		t.Fatal("expected update checks enabled by config")
	}
	dir := t.TempDir()
	p := writeConfig(t, dir, "disabled.yaml", "updateCheck: false\n")
	cfg, err := LoadFile(p)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if cfg.UpdateCheckEnabled() {
		t.Fatal("expected updateCheck: false to disable checks")
	}
}
