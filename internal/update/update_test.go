package update

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIsNewer(t *testing.T) {
	tests := []struct {
		current, latest string
		want            bool
	}{
		{"v1.0.0", "v1.0.1", true},
		{"v1.0.0", "v1.1.0", true},
		{"v1.0.0", "v2.0.0", true},
		{"v1.2.3", "v1.2.3", false},
		{"v1.2.3", "v1.2.2", false},
		{"1.2.3", "v1.2.4", true},
		{"v1.0.0-rc.1", "v1.0.0", true},
		{"v1.0.0", "v1.0.0-rc.1", false},
		{"dev", "v99.0.0", false},
		{"v1.0.0", "not-a-version", false},
	}
	for _, tt := range tests {
		if got := IsNewer(tt.current, tt.latest); got != tt.want {
			t.Errorf("IsNewer(%q, %q) = %v, want %v", tt.current, tt.latest, got, tt.want)
		}
	}
}

func TestNotifyPrintsNewerReleaseAndCaches(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if got := r.Header.Get("User-Agent"); !strings.Contains(got, "kubectl-pvc-explorer/") {
			t.Errorf("unexpected User-Agent: %q", got)
		}
		_, _ = w.Write([]byte(`{"tag_name":"v1.4.0"}`))
	}))
	defer srv.Close()

	cache := filepath.Join(t.TempDir(), "update.json")
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	opts := Options{
		APIURL:    srv.URL,
		CachePath: cache,
		Now:       func() time.Time { return now },
		Out:       &bytes.Buffer{},
	}

	latest, err := Notify(context.Background(), "v1.0.0", opts)
	if err != nil {
		t.Fatalf("Notify: %v", err)
	}
	if latest != "v1.4.0" {
		t.Fatalf("latest = %q", latest)
	}
	out := opts.Out.(*bytes.Buffer).String()
	for _, want := range []string{"new version", "v1.4.0", "v1.0.0", "releases/latest"} {
		if !strings.Contains(out, want) {
			t.Fatalf("notice %q missing %q", out, want)
		}
	}

	// A second check within the interval uses the cache and prints again.
	opts.Out = &bytes.Buffer{}
	if _, err := Notify(context.Background(), "v1.0.0", opts); err != nil {
		t.Fatalf("cached Notify: %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected 1 API call, got %d", calls)
	}
	if !strings.Contains(opts.Out.(*bytes.Buffer).String(), "v1.4.0") {
		t.Fatal("expected cached notice")
	}

	// After the interval it fetches again.
	now = now.Add(DefaultInterval + time.Minute)
	if _, err := Notify(context.Background(), "v1.0.0", opts); err != nil {
		t.Fatalf("refreshed Notify: %v", err)
	}
	if calls != 2 {
		t.Fatalf("expected 2 API calls, got %d", calls)
	}
}

func TestNotifyUpToDateNoOutput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v1.0.0"}`))
	}))
	defer srv.Close()
	var out bytes.Buffer
	latest, err := Notify(context.Background(), "v1.0.0", Options{
		APIURL:    srv.URL,
		CachePath: filepath.Join(t.TempDir(), "update.json"),
		Out:       &out,
	})
	if err != nil {
		t.Fatalf("Notify: %v", err)
	}
	if latest != "" || out.Len() != 0 {
		t.Fatalf("expected no notice, latest=%q out=%q", latest, out.String())
	}
}

func TestNotifySkipsDevVersion(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer srv.Close()
	if _, err := Notify(context.Background(), "dev", Options{APIURL: srv.URL, CachePath: filepath.Join(t.TempDir(), "u.json")}); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("expected dev version to skip update checks")
	}
}

func TestNotifyCachesFailure(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	cache := filepath.Join(t.TempDir(), "update.json")
	opts := Options{APIURL: srv.URL, CachePath: cache, Out: &bytes.Buffer{}}
	if _, err := Notify(context.Background(), "v1.0.0", opts); err == nil {
		t.Fatal("expected error from API failure")
	}
	if _, err := Notify(context.Background(), "v1.0.0", opts); err != nil {
		t.Fatalf("expected cached failure to suppress error, got %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected 1 API call, got %d", calls)
	}
}
