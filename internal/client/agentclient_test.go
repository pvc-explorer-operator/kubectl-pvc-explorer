package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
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
