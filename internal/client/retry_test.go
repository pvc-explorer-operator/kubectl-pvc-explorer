package client

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestAgentClientRetriesTransientStatus(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":"busy"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":"v1"}`))
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	ac.retries = 3
	ac.retryDelay = time.Millisecond

	cfg, err := ac.GetConfig(context.Background())
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if cfg.Version != "v1" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if got := attempts.Load(); got != 3 {
		t.Fatalf("expected 3 attempts, got %d", got)
	}
}

func TestAgentClientRetryExhausted(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"busy"}`))
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	ac.retries = 3
	ac.retryDelay = time.Millisecond

	_, err := ac.GetSpace(context.Background())
	if err == nil || !strings.Contains(err.Error(), "busy") {
		t.Fatalf("expected busy error, got %v", err)
	}
	if got := attempts.Load(); got != 3 {
		t.Fatalf("expected 3 attempts, got %d", got)
	}
}

func TestAgentClientDoesNotRetryClientError(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"not found"}`))
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	ac.retries = 3
	ac.retryDelay = time.Millisecond

	if err := ac.Mkdir(context.Background(), "/data/x"); err == nil {
		t.Fatal("expected error")
	}
	if got := attempts.Load(); got != 1 {
		t.Fatalf("expected 1 attempt, got %d", got)
	}
}

func TestAgentClientRetriesTransportError(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) < 3 {
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Errorf("response writer does not support hijacking")
				return
			}
			conn, _, err := hj.Hijack()
			if err != nil {
				t.Errorf("hijack: %v", err)
				return
			}
			_ = conn.Close()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":"v1"}`))
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	ac.retries = 3
	ac.retryDelay = time.Millisecond

	cfg, err := ac.GetConfig(context.Background())
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if cfg.Version != "v1" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if got := attempts.Load(); got != 3 {
		t.Fatalf("expected 3 attempts, got %d", got)
	}
}

type blindReader struct{ io.Reader }

func TestAgentClientDoesNotRetryUnreplayableBody(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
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
	ac := &AgentClient{
		token:      "test-token",
		localPort:  port,
		started:    true,
		retries:    3,
		retryDelay: time.Millisecond,
	}
	resp, err := ac.doRequest(context.Background(), http.MethodPost, "/api/x", nil,
		blindReader{strings.NewReader("body")})
	if err != nil {
		t.Fatalf("doRequest: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("unexpected status: %d", resp.StatusCode)
	}
	if got := attempts.Load(); got != 1 {
		t.Fatalf("expected 1 attempt for unreplayable body, got %d", got)
	}
}

func TestK8sRetry(t *testing.T) {
	c := &K8sClient{retries: 3, retryDelay: time.Millisecond}
	attempts := 0
	err := c.retry(context.Background(), func() error {
		attempts++
		if attempts < 3 {
			return apierrors.NewServiceUnavailable("busy")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if attempts != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts)
	}
}

func TestK8sRetryDoesNotRetryNotFound(t *testing.T) {
	c := &K8sClient{retries: 3, retryDelay: time.Millisecond}
	attempts := 0
	err := c.retry(context.Background(), func() error {
		attempts++
		return apierrors.NewNotFound(schema.GroupResource{Resource: "pvcexplorers"}, "missing")
	})
	if !apierrors.IsNotFound(err) {
		t.Fatalf("expected not found error, got %v", err)
	}
	if attempts != 1 {
		t.Fatalf("expected 1 attempt, got %d", attempts)
	}
}

func TestIsRetryableError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"service unavailable", apierrors.NewServiceUnavailable("busy"), true},
		{"too many requests", apierrors.NewTooManyRequests("slow down", 1), true},
		{"not found", apierrors.NewNotFound(schema.GroupResource{}, "x"), false},
		{"context canceled", context.Canceled, false},
		{"deadline exceeded", context.DeadlineExceeded, false},
		{"generic", errors.New("boom"), false},
		{"eof", io.EOF, true},
	}
	for _, tt := range tests {
		if got := isRetryableError(tt.err); got != tt.want {
			t.Fatalf("%s: isRetryableError() = %v, want %v", tt.name, got, tt.want)
		}
	}
}
