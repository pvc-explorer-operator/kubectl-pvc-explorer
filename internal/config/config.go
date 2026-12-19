package config

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	sigsyaml "sigs.k8s.io/yaml"
)

const (
	// EnvConfigPath is the environment variable overriding the config file path.
	EnvConfigPath = "PVC_EXPLORER_CONFIG"
	// DefaultFileName is the config file name in the user's home directory.
	DefaultFileName = ".kubectl-pvc.yaml"
)

// Config holds persistent CLI defaults loaded from a YAML config file.
type Config struct {
	Namespace   string `json:"namespace,omitempty"`
	Kubeconfig  string `json:"kubeconfig,omitempty"`
	Context     string `json:"context,omitempty"`
	Timeout     string `json:"timeout,omitempty"`
	Retries     int    `json:"retries,omitempty"`
	Verbose     bool   `json:"verbose,omitempty"`
	UpdateCheck *bool  `json:"updateCheck,omitempty"`
}

// DefaultRetries is the default number of attempts for transient API failures.
const DefaultRetries = 3

// ParseRetries returns the configured retry attempt count, defaulting to
// DefaultRetries when unset.
func (c *Config) ParseRetries() (int, error) {
	if c == nil || c.Retries == 0 {
		return DefaultRetries, nil
	}
	if c.Retries < 0 {
		return 0, fmt.Errorf("retries must be positive, got %d", c.Retries)
	}
	return c.Retries, nil
}

// UpdateCheckEnabled reports whether startup update checks are enabled. It
// defaults to true when not configured.
func (c *Config) UpdateCheckEnabled() bool {
	if c == nil || c.UpdateCheck == nil {
		return true
	}
	return *c.UpdateCheck
}

// ParseTimeout parses the configured timeout duration.
// An empty value means no timeout.
func (c *Config) ParseTimeout() (time.Duration, error) {
	if c == nil || strings.TrimSpace(c.Timeout) == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(c.Timeout)
	if err != nil {
		return 0, fmt.Errorf("invalid timeout %q: %w", c.Timeout, err)
	}
	if d < 0 {
		return 0, fmt.Errorf("timeout must be non-negative, got %q", c.Timeout)
	}
	return d, nil
}

// LoadFile reads and parses a config file.
func LoadFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := sigsyaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	return &cfg, nil
}

// Load loads the config file with precedence:
// --config flag > $PVC_EXPLORER_CONFIG > ~/.kubectl-pvc.yaml.
// A missing default config file is not an error.
func Load(flagPath string) (*Config, error) {
	if flagPath != "" {
		return LoadFile(expandHome(flagPath))
	}
	if envPath := os.Getenv(EnvConfigPath); envPath != "" {
		return LoadFile(expandHome(envPath))
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home directory: %w", err)
	}
	cfg, err := LoadFile(filepath.Join(home, DefaultFileName))
	if errors.Is(err, os.ErrNotExist) {
		return &Config{}, nil
	}
	return cfg, err
}

func expandHome(path string) string {
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
	}
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

type contextKey struct{}

// WithContext stores the loaded config in a command context.
func WithContext(ctx context.Context, cfg *Config) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, contextKey{}, cfg)
}

// FromContext returns the loaded config from a context, or an empty config.
func FromContext(ctx context.Context) *Config {
	if ctx != nil {
		if cfg, ok := ctx.Value(contextKey{}).(*Config); ok && cfg != nil {
			return cfg
		}
	}
	return &Config{}
}
