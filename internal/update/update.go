// Package update checks whether a newer release of kubectl-pvc is available.
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultAPIURL is the GitHub API endpoint for the latest release.
	DefaultAPIURL = "https://api.github.com/repos/pvc-explorer-operator/kubectl-pvc-explorer/releases/latest"
	// DefaultInterval is how long a successful or failed check is cached.
	DefaultInterval = 24 * time.Hour
	// DefaultTimeout bounds the startup update check.
	DefaultTimeout = 1500 * time.Millisecond
)

// Options configures an update check.
type Options struct {
	APIURL    string
	CachePath string
	Interval  time.Duration
	Now       func() time.Time
	Client    *http.Client
	Out       io.Writer
}

type cacheState struct {
	CheckedAt time.Time `json:"checkedAt"`
	Latest    string    `json:"latest,omitempty"`
}

// CachePath returns the default update-check cache path.
func CachePath() string {
	dir, err := os.UserCacheDir()
	if err != nil || dir == "" {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "kubectl-pvc-explorer", "update-check.json")
}

// Notify checks for a newer release and writes a notice to opts.Out when one
// is available. Errors are returned for callers that want to log them; the
// plugin ignores them so update checks never break a command.
func Notify(ctx context.Context, currentVersion string, opts Options) (string, error) {
	if skipVersion(currentVersion) {
		return "", nil
	}
	if opts.APIURL == "" {
		opts.APIURL = DefaultAPIURL
	}
	if opts.CachePath == "" {
		opts.CachePath = CachePath()
	}
	if opts.Interval <= 0 {
		opts.Interval = DefaultInterval
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Client == nil {
		opts.Client = &http.Client{Timeout: DefaultTimeout}
	}
	if opts.Out == nil {
		opts.Out = os.Stderr
	}

	now := opts.Now()
	latest, fresh := readCache(opts.CachePath, now, opts.Interval)
	if !fresh {
		fetched, err := fetchLatest(ctx, opts.Client, opts.APIURL, currentVersion)
		if err != nil {
			// Cache failures too so offline users are not delayed on every command.
			writeCache(opts.CachePath, cacheState{CheckedAt: now})
			return "", err
		}
		latest = fetched
		writeCache(opts.CachePath, cacheState{CheckedAt: now, Latest: latest})
	}
	if latest == "" || !IsNewer(currentVersion, latest) {
		return "", nil
	}
	_, _ = fmt.Fprintf(opts.Out,
		"A new version of kubectl-pvc is available: %s (current: %s). See https://github.com/pvc-explorer-operator/kubectl-pvc-explorer/releases/latest\n",
		latest, currentVersion)
	return latest, nil
}

func skipVersion(v string) bool {
	v = strings.TrimSpace(v)
	return v == "" || v == "dev" || v == "none" || v == "unknown"
}

func readCache(path string, now time.Time, interval time.Duration) (string, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	var st cacheState
	if err := json.Unmarshal(data, &st); err != nil {
		return "", false
	}
	if st.CheckedAt.IsZero() || now.Sub(st.CheckedAt) >= interval || now.Before(st.CheckedAt.Add(-time.Minute)) {
		return "", false
	}
	return st.Latest, true
}

func writeCache(path string, st cacheState) {
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return
	}
	data, err := json.Marshal(st)
	if err != nil {
		return
	}
	_ = os.WriteFile(path, data, 0600)
}

func fetchLatest(ctx context.Context, client *http.Client, apiURL, currentVersion string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "kubectl-pvc-explorer/"+currentVersion)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("update check: %s", resp.Status)
	}
	var payload struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return "", err
	}
	if strings.TrimSpace(payload.TagName) == "" {
		return "", fmt.Errorf("update check: missing tag_name")
	}
	return payload.TagName, nil
}

// IsNewer reports whether latest is a newer version than current. Versions are
// compared using semver numeric components; pre-release versions sort before
// the corresponding release.
func IsNewer(current, latest string) bool {
	c, okC := parseVersion(current)
	l, okL := parseVersion(latest)
	if !okC || !okL {
		return false
	}
	for i := range 3 {
		if l.nums[i] != c.nums[i] {
			return l.nums[i] > c.nums[i]
		}
	}
	if c.prerelease == l.prerelease {
		return false
	}
	if c.prerelease == "" {
		return false
	}
	if l.prerelease == "" {
		return true
	}
	return l.prerelease > c.prerelease
}

type version struct {
	nums       [3]int
	prerelease string
}

func parseVersion(v string) (version, bool) {
	v = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "v"))
	if v == "" {
		return version{}, false
	}
	core := v
	pre := ""
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		core = v[:i]
		if v[i] == '-' {
			rest := v[i+1:]
			if j := strings.IndexByte(rest, '+'); j >= 0 {
				rest = rest[:j]
			}
			pre = rest
		}
	}
	parts := strings.Split(core, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return version{}, false
	}
	var out version
	for i := range parts {
		n, err := strconv.Atoi(parts[i])
		if err != nil || n < 0 {
			return version{}, false
		}
		out.nums[i] = n
	}
	out.prerelease = pre
	return out, true
}
