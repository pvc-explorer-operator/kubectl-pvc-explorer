package client

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/logging"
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

func TestRenamePath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("unexpected method: %s", r.Method)
		}
		if r.URL.Path != "/api/rename" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("unexpected content type: %q", ct)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("unexpected authorization: %q", r.Header.Get("Authorization"))
		}
		var body struct {
			From string `json:"from"`
			To   string `json:"to"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		if body.From != "/data/old.txt" || body.To != "/data/new.txt" {
			t.Errorf("unexpected body: %+v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"from":"/data/old.txt","to":"/data/new.txt"}`))
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	if err := ac.RenamePath(context.Background(), "/data/old.txt", "/data/new.txt"); err != nil {
		t.Fatalf("RenamePath: %v", err)
	}
}

func TestRenamePathAgentErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"source-not-found", http.StatusNotFound, `{"error":"source not found"}`, "source not found"},
		{"read-only", http.StatusForbidden, `{"error":"read-only mode"}`, "read-only mode"},
		{"bad-destination", http.StatusBadRequest, `{"error":"bad destination path"}`, "bad destination path"},
		{"plain-body", http.StatusInternalServerError, "rename failed", "rename failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			ac := testAgentClient(t, srv.URL)
			err := ac.RenamePath(context.Background(), "/data/old.txt", "/data/new.txt")
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %q does not contain %q", err, tt.want)
			}
		})
	}
}

func TestRenamePathRejectsInvalidPaths(t *testing.T) {
	cases := [][2]string{
		{"", "/data/new.txt"},
		{"/data/old.txt", ""},
		{"/", "/data/new.txt"},
		{"/data/old.txt", "/"},
		{".", "/data/new.txt"},
		{"/data/old.txt", "a/.."},
	}
	for _, tc := range cases {
		ac := &AgentClient{}
		if err := ac.RenamePath(context.Background(), tc[0], tc[1]); err == nil {
			t.Fatalf("expected invalid paths %q -> %q to be rejected", tc[0], tc[1])
		}
	}
}

func TestGetSpace(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected method: %s", r.Method)
		}
		if r.URL.Path != "/api/space" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("unexpected authorization: %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"used":1073741824,"total":10737418240,"free":9663676416}`))
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	info, err := ac.GetSpace(context.Background())
	if err != nil {
		t.Fatalf("GetSpace: %v", err)
	}
	if info.Used != 1073741824 || info.Total != 10737418240 || info.Free != 9663676416 {
		t.Fatalf("unexpected space info: %+v", info)
	}
}

func TestGetSpaceError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"internal error"}`))
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	if _, err := ac.GetSpace(context.Background()); err == nil {
		t.Fatal("expected error for non-200 response")
	} else if !strings.Contains(err.Error(), "internal error") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestMkdir(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("unexpected method: %s", r.Method)
		}
		if r.URL.Path != "/api/mkdir" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("path"); got != "/data/new/dir" {
			t.Errorf("unexpected path query: %q", got)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("unexpected authorization: %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"created":"/data/new/dir"}`))
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	if err := ac.Mkdir(context.Background(), "/data/new/dir"); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
}

func TestMkdirAgentErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"read-only", http.StatusForbidden, `{"error":"read-only mode"}`, "read-only mode"},
		{"bad-path", http.StatusBadRequest, `{"error":"bad path"}`, "bad path"},
		{"failed", http.StatusInternalServerError, `{"error":"mkdir failed"}`, "mkdir failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			ac := testAgentClient(t, srv.URL)
			err := ac.Mkdir(context.Background(), "/data/new")
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %q does not contain %q", err, tt.want)
			}
		})
	}
}

func TestMkdirRejectsEmptyPath(t *testing.T) {
	ac := &AgentClient{}
	if err := ac.Mkdir(context.Background(), ""); err == nil {
		t.Fatal("expected empty path to be rejected")
	}
}

func TestChmod(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("unexpected method: %s", r.Method)
		}
		if r.URL.Path != "/api/chmod" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("path"); got != "/data/file" {
			t.Errorf("unexpected path query: %q", got)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("unexpected authorization: %q", r.Header.Get("Authorization"))
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("unexpected content type: %q", ct)
		}
		var body struct {
			Mode string `json:"mode"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		if body.Mode != "0755" {
			t.Errorf("unexpected body: %+v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"changed":"/data/file","mode":"0755"}`))
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	if err := ac.Chmod(context.Background(), "/data/file", "0755"); err != nil {
		t.Fatalf("Chmod: %v", err)
	}
}

func TestChmodAgentErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"read-only", http.StatusForbidden, `{"error":"read-only mode"}`, "read-only mode"},
		{"invalid-mode", http.StatusBadRequest, `{"error":"invalid mode"}`, "invalid mode"},
		{"not-found", http.StatusNotFound, `{"error":"not found"}`, "not found"},
		{"permission-denied", http.StatusForbidden, `{"error":"permission denied"}`, "permission denied"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			ac := testAgentClient(t, srv.URL)
			err := ac.Chmod(context.Background(), "/data/file", "755")
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %q does not contain %q", err, tt.want)
			}
		})
	}
}

func TestChmodRejectsInvalidInput(t *testing.T) {
	ac := &AgentClient{}
	if err := ac.Chmod(context.Background(), "", "755"); err == nil {
		t.Fatal("expected empty path to be rejected")
	}
	for _, mode := range []string{"", "abc", "888", "7777", "-1", "u+x"} {
		if err := ac.Chmod(context.Background(), "/data/file", mode); err == nil {
			t.Fatalf("expected mode %q to be rejected", mode)
		}
	}
}

func TestChown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("unexpected method: %s", r.Method)
		}
		if r.URL.Path != "/api/chown" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("path"); got != "/data/file" {
			t.Errorf("unexpected path query: %q", got)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("unexpected authorization: %q", r.Header.Get("Authorization"))
		}
		var body struct {
			UID int `json:"uid"`
			GID int `json:"gid"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		if body.UID != 1000 || body.GID != 2000 {
			t.Errorf("unexpected body: %+v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"changed":"/data/file","uid":1000,"gid":2000}`))
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	if err := ac.Chown(context.Background(), "/data/file", 1000, 2000); err != nil {
		t.Fatalf("Chown: %v", err)
	}
}

func TestChownAgentErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"read-only", http.StatusForbidden, `{"error":"read-only mode"}`, "read-only mode"},
		{"not-found", http.StatusNotFound, `{"error":"not found"}`, "not found"},
		{"permission-denied", http.StatusForbidden, `{"error":"permission denied"}`, "permission denied"},
		{"failed", http.StatusInternalServerError, `{"error":"chown failed"}`, "chown failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			ac := testAgentClient(t, srv.URL)
			err := ac.Chown(context.Background(), "/data/file", 1000, 2000)
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %q does not contain %q", err, tt.want)
			}
		})
	}
}

func TestChownRejectsInvalidInput(t *testing.T) {
	ac := &AgentClient{}
	if err := ac.Chown(context.Background(), "", 1000, -1); err == nil {
		t.Fatal("expected empty path to be rejected")
	}
	for _, tc := range [][2]int{{-1, 0}, {1000, -2}, {-1, -1}} {
		if err := ac.Chown(context.Background(), "/data/file", tc[0], tc[1]); err == nil {
			t.Fatalf("expected invalid ownership %v to be rejected", tc)
		}
	}
}

func TestDownloadStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/download" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("path"); got != "/data/file.txt" {
			t.Errorf("unexpected path query: %q", got)
		}
		w.Header().Set("Content-Disposition", `attachment; filename="file.txt"`)
		_, _ = w.Write([]byte("streamed content"))
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	rc, disp, err := ac.DownloadStream(context.Background(), "/data/file.txt")
	if err != nil {
		t.Fatalf("DownloadStream: %v", err)
	}
	defer func() { _ = rc.Close() }()
	body, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("read stream: %v", err)
	}
	if string(body) != "streamed content" {
		t.Fatalf("body = %q", body)
	}
	if !strings.Contains(disp, "file.txt") {
		t.Fatalf("disposition = %q", disp)
	}
}

func TestDownloadStreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"not found"}`))
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	if _, _, err := ac.DownloadStream(context.Background(), "/data/missing"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found error, got %v", err)
	}
}

func TestUploadStream(t *testing.T) {
	type received struct {
		path     string
		filename string
		formName string
		content  string
		err      error
	}
	gotCh := make(chan received, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var got received
		got.path = r.URL.Query().Get("path")
		if r.URL.Path != "/api/upload" {
			got.err = io.ErrUnexpectedEOF
		}
		mr, err := r.MultipartReader()
		if err != nil {
			got.err = err
			gotCh <- got
			http.Error(w, `{"error":"bad upload"}`, http.StatusBadRequest)
			return
		}
		part, err := mr.NextPart()
		if err != nil {
			got.err = err
			gotCh <- got
			http.Error(w, `{"error":"bad upload"}`, http.StatusBadRequest)
			return
		}
		got.formName = part.FormName()
		got.filename = part.FileName()
		data, err := io.ReadAll(part)
		if err != nil {
			got.err = err
		}
		got.content = string(data)
		gotCh <- got
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"uploaded":"/data/file.txt"}`))
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	if err := ac.UploadStream(context.Background(), "/data", "file.txt", strings.NewReader("hello streaming")); err != nil {
		t.Fatalf("UploadStream: %v", err)
	}
	got := <-gotCh
	if got.err != nil {
		t.Fatalf("server error: %v", got.err)
	}
	if got.path != "/data" || got.filename != "file.txt" || got.formName != "file" || got.content != "hello streaming" {
		t.Fatalf("unexpected upload: %+v", got)
	}
}

func TestUploadStreamErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"upload failed"}`))
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	err := ac.UploadStream(context.Background(), "/data", "file.txt", strings.NewReader("hello"))
	if err == nil || !strings.Contains(err.Error(), "upload failed") {
		t.Fatalf("expected upload error, got %v", err)
	}
	if err := ac.UploadStream(context.Background(), "/data", "", strings.NewReader("hello")); err == nil {
		t.Fatal("expected filename validation error")
	}
}

func TestUploadStreamServerRejectsBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"bad upload"}`))
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	// A large body should not deadlock if the server replies without reading it.
	err := ac.UploadStream(context.Background(), "/data", "file.txt", strings.NewReader(strings.Repeat("x", 1<<20)))
	if err == nil || !strings.Contains(err.Error(), "bad upload") {
		t.Fatalf("expected bad upload error, got %v", err)
	}
}

func TestDebugLoggingIncludesRequestStatusAndTiming(t *testing.T) {
	logging.SetEnabled(true)
	defer logging.SetEnabled(false)
	var buf bytes.Buffer
	logging.SetOutput(&buf)
	defer logging.SetOutput(nil)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"readonly":false}`))
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	if _, err := ac.GetConfig(context.Background()); err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"DEBUG",
		"GET http://127.0.0.1:",
		"/api/config",
		"status=200",
		"200 OK",
		"duration=",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("debug log %q missing %q", out, want)
		}
	}
	if strings.Contains(out, "test-token") {
		t.Fatalf("debug log leaked auth token: %q", out)
	}
}

func TestSetForceRW(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("unexpected method: %s", r.Method)
		}
		if r.URL.Path != "/api/mode" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		var req struct {
			ForceRW bool `json:"forceRW"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if !req.ForceRW {
			t.Errorf("expected forceRW=true")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"forceRW":true}`))
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	if err := ac.SetForceRW(context.Background(), true); err != nil {
		t.Fatalf("SetForceRW: %v", err)
	}
}

func TestSetForceRWErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"nope"}`, http.StatusInternalServerError)
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	if err := ac.SetForceRW(context.Background(), true); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("expected error containing nope, got %v", err)
	}
}
