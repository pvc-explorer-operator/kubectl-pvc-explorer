package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestGetConfig(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/config" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("unexpected authorization: %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"readonly": true,
			"forceRW": false,
			"pvcWatch": true,
			"cluster": "prod",
			"namespace": "demo",
			"pvc": "data-pvc",
			"pod": "data-pvc-agent-abc",
			"version": "12345"
		}`))
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}

	ac := &AgentClient{token: "test-token", localPort: port, started: true}
	cfg, err := ac.GetConfig(context.Background())
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if !cfg.ReadOnly || cfg.ForceRW || !cfg.PVCWatch {
		t.Fatalf("unexpected flags: %+v", cfg)
	}
	if cfg.Cluster != "prod" || cfg.Namespace != "demo" || cfg.PVC != "data-pvc" ||
		cfg.Pod != "data-pvc-agent-abc" || cfg.Version != "12345" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestGetConfigErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}

	ac := &AgentClient{token: "test-token", localPort: port, started: true}
	if _, err := ac.GetConfig(context.Background()); err == nil {
		t.Fatal("expected error for non-200 response")
	}
}

func TestRemovePath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("unexpected method: %s", r.Method)
		}
		if r.URL.Path != "/api/files" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("path"); got != "/data/old.txt" {
			t.Errorf("unexpected path query: %q", got)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("unexpected authorization: %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"deleted":"/data/old.txt"}`))
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	if err := ac.RemovePath(context.Background(), "/data/old.txt"); err != nil {
		t.Fatalf("RemovePath: %v", err)
	}
}

func TestRemovePathAgentErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"read-only", http.StatusForbidden, `{"error":"read-only mode"}`, "read-only mode"},
		{"not-found", http.StatusNotFound, `{"error":"not found"}`, "not found"},
		{"plain-body", http.StatusInternalServerError, "boom", "boom"},
		{"empty-body", http.StatusBadGateway, "", "502"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			ac := testAgentClient(t, srv.URL)
			err := ac.RemovePath(context.Background(), "/data/old.txt")
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %q does not contain %q", err, tt.want)
			}
		})
	}
}

func TestRemovePathRejectsRoot(t *testing.T) {
	for _, p := range []string{"", "/", ".", "..", "a/.."} {
		ac := &AgentClient{}
		if err := ac.RemovePath(context.Background(), p); err == nil {
			t.Fatalf("expected root path %q to be rejected", p)
		}
	}
}

func testAgentClient(t *testing.T, rawURL string) *AgentClient {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return &AgentClient{token: "test-token", localPort: port, started: true}
}
