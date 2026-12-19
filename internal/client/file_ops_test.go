package client

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pvcv1 "github.com/pvc-explorer-operator/pvc-explorer/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestListFiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/files" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if got := r.URL.Query().Get("path"); got != "/data" {
			t.Errorf("path query = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"path":"/data","entries":[{"name":"a.txt","size":3,"isDir":false,"modTime":"2026-01-01T00:00:00Z"}]}`))
	}))
	defer srv.Close()

	ac := testAgentClient(t, srv.URL)
	resp, err := ac.ListFiles(context.Background(), "/data")
	if err != nil {
		t.Fatalf("ListFiles: %v", err)
	}
	if resp.Path != "/data" || len(resp.Entries) != 1 || resp.Entries[0].Name != "a.txt" || resp.Entries[0].Size != 3 {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestListFilesError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusBadRequest)
	}))
	defer srv.Close()
	ac := testAgentClient(t, srv.URL)
	if _, err := ac.ListFiles(context.Background(), "/data"); err == nil || !strings.Contains(err.Error(), "list files") {
		t.Fatalf("expected list files error, got %v", err)
	}
}

func TestCatFileFromDownloadEndpoint(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/api/files":
			http.Error(w, "not a listing", http.StatusNotFound)
		case "/api/download":
			_, _ = w.Write([]byte("file contents"))
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	ac := testAgentClient(t, srv.URL)
	data, err := ac.CatFile(context.Background(), "/data/file.txt")
	if err != nil {
		t.Fatalf("CatFile: %v", err)
	}
	if string(data) != "file contents" {
		t.Fatalf("data = %q", data)
	}
	if len(paths) != 2 || paths[0] != "/api/files" || paths[1] != "/api/download" {
		t.Fatalf("paths = %v", paths)
	}
}

func TestCatFileReturnsJSONListingDirectly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/files" {
			t.Errorf("unexpected fallback to %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"path":"/data","entries":[]}`))
	}))
	defer srv.Close()
	ac := testAgentClient(t, srv.URL)
	data, err := ac.CatFile(context.Background(), "/data")
	if err != nil {
		t.Fatalf("CatFile: %v", err)
	}
	if !strings.Contains(string(data), `"entries":[]`) {
		t.Fatalf("data = %q", data)
	}
}

func TestCatFileError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "missing", http.StatusNotFound)
	}))
	defer srv.Close()
	ac := testAgentClient(t, srv.URL)
	if _, err := ac.CatFile(context.Background(), "/missing"); err == nil || !strings.Contains(err.Error(), "cat") {
		t.Fatalf("expected cat error, got %v", err)
	}
}

func TestDownloadFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/download" || r.URL.Query().Get("path") != "/data/file.txt" {
			t.Errorf("unexpected request: %s", r.URL.String())
		}
		w.Header().Set("Content-Disposition", `attachment; filename="file.txt"`)
		_, _ = w.Write([]byte("contents"))
	}))
	defer srv.Close()
	ac := testAgentClient(t, srv.URL)
	data, disp, err := ac.DownloadFile(context.Background(), "/data/file.txt")
	if err != nil {
		t.Fatalf("DownloadFile: %v", err)
	}
	if string(data) != "contents" || !strings.Contains(disp, "file.txt") {
		t.Fatalf("data=%q disp=%q", data, disp)
	}
}

func TestDownloadFileError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	ac := testAgentClient(t, srv.URL)
	if _, _, err := ac.DownloadFile(context.Background(), "/data/file.txt"); err == nil || !strings.Contains(err.Error(), "download") {
		t.Fatalf("expected download error, got %v", err)
	}
}

func TestWriteFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/api/edit" || r.URL.Query().Get("path") != "/data/file.txt" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != "new data" {
			t.Errorf("body = %q", body)
		}
		_, _ = w.Write([]byte(`{"edited":"/data/file.txt"}`))
	}))
	defer srv.Close()
	ac := testAgentClient(t, srv.URL)
	if err := ac.WriteFile(context.Background(), "/data/file.txt", []byte("new data")); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

func TestWriteFileError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"read-only mode"}`, http.StatusForbidden)
	}))
	defer srv.Close()
	ac := testAgentClient(t, srv.URL)
	if err := ac.WriteFile(context.Background(), "/data/file.txt", []byte("x")); err == nil || !strings.Contains(err.Error(), "read-only mode") {
		t.Fatalf("expected write error, got %v", err)
	}
}

func TestUploadFile(t *testing.T) {
	dir := t.TempDir()
	local := filepath.Join(dir, "upload.txt")
	if err := os.WriteFile(local, []byte("upload body"), 0600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/upload" || r.URL.Query().Get("path") != "/data" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse multipart: %v", err)
		}
		f, hdr, err := r.FormFile("file")
		if err != nil {
			t.Errorf("form file: %v", err)
		} else {
			body, _ := io.ReadAll(f)
			_ = f.Close()
			if hdr.Filename != "upload.txt" || string(body) != "upload body" {
				t.Errorf("uploaded %q = %q", hdr.Filename, body)
			}
		}
		_, _ = w.Write([]byte(`{"uploaded":"/data/upload.txt"}`))
	}))
	defer srv.Close()
	ac := testAgentClient(t, srv.URL)
	if err := ac.UploadFile(context.Background(), "/data", local); err != nil {
		t.Fatalf("UploadFile: %v", err)
	}
}

func TestUploadFileMissingLocal(t *testing.T) {
	ac := testAgentClient(t, "http://127.0.0.1:1")
	if err := ac.UploadFile(context.Background(), "/data", filepath.Join(t.TempDir(), "missing")); err == nil || !strings.Contains(err.Error(), "open local file") {
		t.Fatalf("expected open local file error, got %v", err)
	}
}

func TestSummaries(t *testing.T) {
	e := pvcv1.PVCExplorer{
		ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns"},
		Spec:       pvcv1.PVCExplorerSpec{PVCName: "data", Mode: pvcv1.ExplorerModeDeployment},
		Status: pvcv1.PVCExplorerStatus{
			Phase:         pvcv1.ExplorerPhaseRunning,
			Mount:         pvcv1.MountStatus{ReadOnly: true},
			AgentEndpoint: "http://agent",
		},
	}
	got := ToSummary(e)
	if got.Name != "demo" || got.Namespace != "ns" || got.PVCName != "data" ||
		got.Mode != "Deployment" || got.Phase != "Running" || !got.ReadOnly || got.AgentEndpoint != "http://agent" {
		t.Fatalf("unexpected summary: %+v", got)
	}
	s := pvcv1.PVCExplorerScope{
		ObjectMeta: metav1.ObjectMeta{Name: "prod"},
		Spec: pvcv1.PVCExplorerScopeSpec{
			DeletionPolicy: pvcv1.DeletionPolicyCleanup,
			Discovery:      pvcv1.ScopeDiscoverySpec{Mode: pvcv1.DiscoveryModeAuto},
		},
		Status: pvcv1.PVCExplorerScopeStatus{NamespaceCount: 3, ExplorerCount: 7},
	}
	ss := ToScopeSummary(s)
	if ss.Name != "prod" || ss.NamespaceCount != 3 || ss.ExplorerCount != 7 ||
		ss.DeletionPolicy != string(pvcv1.DeletionPolicyCleanup) || ss.DiscoveryMode != string(pvcv1.DiscoveryModeAuto) {
		t.Fatalf("unexpected scope summary: %+v", ss)
	}
}

func TestAgentClientClose(t *testing.T) {
	stop := make(chan struct{})
	ac := &AgentClient{stopCh: stop}
	ac.Close()
	select {
	case <-stop:
	default:
		t.Fatal("Close did not close stop channel")
	}
	// Close with nil stop channel must not panic.
	(&AgentClient{}).Close()
}
