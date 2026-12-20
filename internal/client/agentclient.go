package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/logging"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/transport/spdy"
)

const (
	headerContentType = "Content-Type"
	contentTypeJSON   = "application/json"
)

type AgentClient struct {
	token   string
	podName string
	ns      string
	port    int
	typed   kubernetes.Interface
	config  *rest.Config

	stopCh    chan struct{}
	errCh     chan error
	localPort int
	started   bool

	retries    int
	retryDelay time.Duration
}

func NewAgentClient(ctx context.Context, k8s *K8sClient, ns, name string) (*AgentClient, error) {
	e, err := k8s.GetExplorer(ctx, ns, name)
	if err != nil {
		return nil, err
	}

	if e.Status.Phase != "Running" {
		return nil, fmt.Errorf("explorer %s/%s is not running (phase: %s)", ns, name, e.Status.Phase)
	}

	token, err := k8s.GetAgentToken(ctx, ns, name)
	if err != nil {
		return nil, err
	}

	podName, err := k8s.GetAgentPodName(ctx, ns, name)
	if err != nil {
		return nil, err
	}

	return &AgentClient{
		token:      token,
		podName:    podName,
		ns:         ns,
		port:       int(e.Spec.Port),
		typed:      k8s.typed,
		config:     k8s.config,
		errCh:      make(chan error, 1),
		retries:    k8s.retries,
		retryDelay: k8s.retryDelay,
	}, nil
}

func (c *AgentClient) ensureTunnel(ctx context.Context) error {
	if c.started {
		return nil
	}

	endpointURL := c.typed.CoreV1().RESTClient().Post().
		Namespace(c.ns).
		Resource("pods").
		Name(c.podName).
		SubResource("portforward").
		URL()

	transport, upgrader, err := spdy.RoundTripperFor(c.config)
	if err != nil {
		return fmt.Errorf("spdy transport: %w", err)
	}
	dialer := spdy.NewDialer(upgrader, &http.Client{Transport: transport}, "POST", endpointURL)

	stopCh := make(chan struct{})
	readyCh := make(chan struct{})

	fw, err := portforward.New(dialer, []string{fmt.Sprintf("0:%d", c.port)}, stopCh, readyCh, io.Discard, io.Discard)
	if err != nil {
		return fmt.Errorf("create portforward: %w", err)
	}

	go func() {
		if err := fw.ForwardPorts(); err != nil {
			c.errCh <- err
		}
	}()

	select {
	case <-readyCh:
		ports, err := fw.GetPorts()
		if err != nil {
			return fmt.Errorf("get forwarded ports: %w", err)
		}
		if len(ports) == 0 {
			return fmt.Errorf("no forwarded ports")
		}
		c.localPort = int(ports[0].Local)
		c.stopCh = stopCh
		c.started = true
		logging.Debugf("agent port-forward ready: %s/%s -> 127.0.0.1:%d", c.ns, c.podName, c.localPort)
		return nil
	case err := <-c.errCh:
		logging.Debugf("agent port-forward failed: %v", err)
		return fmt.Errorf("portforward: %w", err)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *AgentClient) doRequest(ctx context.Context, method, agentPath string, headers map[string]string, body io.Reader) (*http.Response, error) {
	if err := c.ensureTunnel(ctx); err != nil {
		return nil, err
	}

	snapshot, replayable := bodySnapshot(body)
	canRetry := body == nil || replayable
	attempts := retryAttempts(c.retries)
	base := retryBaseDelay(c.retryDelay)
	endpoint := fmt.Sprintf("http://127.0.0.1:%d%s", c.localPort, agentPath)

	logging.Debugf("agent request %s %s (attempts=%d)", method, endpoint, attempts)
	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		attemptStart := time.Now()
		var attemptBody io.Reader
		if body != nil {
			if replayable {
				attemptBody = bytes.NewReader(snapshot)
			} else {
				attemptBody = body
			}
		}

		req, err := http.NewRequestWithContext(ctx, method, endpoint, attemptBody)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		for k, v := range headers {
			req.Header.Set(k, v)
		}

		client := &http.Client{}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("agent request: %w", err)
			logging.Debugf("agent response %s %s attempt=%d/%d error=%v duration=%s",
				method, endpoint, attempt, attempts, err, time.Since(attemptStart))
			if attempt >= attempts || !canRetry || !isRetryableError(err) {
				return nil, lastErr
			}
			if waitErr := waitRetry(ctx, base, attempt); waitErr != nil {
				return nil, lastErr
			}
			continue
		}
		logging.Debugf("agent response %s %s attempt=%d/%d status=%d %s duration=%s",
			method, endpoint, attempt, attempts, resp.StatusCode, resp.Status, time.Since(attemptStart))
		if isRetryableStatus(resp.StatusCode) && attempt < attempts && canRetry {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("agent request: %s", resp.Status)
			if waitErr := waitRetry(ctx, base, attempt); waitErr != nil {
				return nil, lastErr
			}
			continue
		}
		return resp, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("agent request failed")
	}
	return nil, lastErr
}

func isRetryableStatus(code int) bool {
	return code == http.StatusTooManyRequests || code >= 500
}

// bodySnapshot copies a replayable request body so it can be resent on retry.
func bodySnapshot(body io.Reader) ([]byte, bool) {
	if body == nil {
		return nil, true
	}
	switch b := body.(type) {
	case *bytes.Buffer:
		return append([]byte(nil), b.Bytes()...), true
	case *bytes.Reader:
		data := make([]byte, b.Len())
		if _, err := io.ReadFull(b, data); err != nil {
			return nil, false
		}
		return data, true
	case *strings.Reader:
		data := make([]byte, b.Len())
		if _, err := io.ReadFull(b, data); err != nil {
			return nil, false
		}
		return data, true
	}
	return nil, false
}

type AgentConfig struct {
	ReadOnly  bool   `json:"readonly"`
	ForceRW   bool   `json:"forceRW"`
	PVCWatch  bool   `json:"pvcWatch"`
	Cluster   string `json:"cluster"`
	Namespace string `json:"namespace"`
	PVC       string `json:"pvc"`
	Pod       string `json:"pod"`
	Version   string `json:"version"`
}

func (c *AgentClient) GetConfig(ctx context.Context) (*AgentConfig, error) {
	resp, err := c.doRequest(ctx, http.MethodGet, "/api/config", nil, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("get agent config: %s %s", resp.Status, string(b))
	}
	var cfg AgentConfig
	if err := json.NewDecoder(resp.Body).Decode(&cfg); err != nil {
		return nil, fmt.Errorf("decode agent config: %w", err)
	}
	return &cfg, nil
}

type FileEntry struct {
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	IsDir       bool   `json:"isDir"`
	ModTime     string `json:"modTime"`
	Mode        string `json:"mode,omitempty"`
	Permissions string `json:"permissions,omitempty"`
	Owner       string `json:"owner,omitempty"`
	Group       string `json:"group,omitempty"`
}

type ListResponse struct {
	Path    string      `json:"path"`
	Entries []FileEntry `json:"entries"`
}

func (c *AgentClient) ListFiles(ctx context.Context, p string) (*ListResponse, error) {
	resp, err := c.doRequest(ctx, http.MethodGet, "/api/files?path="+url.QueryEscape(p), nil, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("list files: %s %s", resp.Status, string(b))
	}
	var result ListResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *AgentClient) CatFile(ctx context.Context, p string) ([]byte, error) {
	resp, err := c.doRequest(ctx, http.MethodGet, "/api/files?path="+url.QueryEscape(p), nil, nil)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode == http.StatusOK {
		body, rerr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if rerr != nil {
			return nil, rerr
		}
		var test ListResponse
		if json.Unmarshal(body, &test) == nil {
			return body, nil
		}
	}
	_ = resp.Body.Close()

	resp2, err := c.doRequest(ctx, http.MethodGet, "/api/download?path="+url.QueryEscape(p), nil, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp2.Body.Close() }()
	if resp2.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp2.Body)
		return nil, fmt.Errorf("cat: %s %s", resp2.Status, string(b))
	}
	return io.ReadAll(resp2.Body)
}

func (c *AgentClient) DownloadFile(ctx context.Context, p string) ([]byte, string, error) {
	resp, err := c.doRequest(ctx, http.MethodGet, "/api/download?path="+url.QueryEscape(p), nil, nil)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return nil, "", fmt.Errorf("download: %s %s", resp.Status, string(b))
	}
	body, err := io.ReadAll(resp.Body)
	disp := resp.Header.Get("Content-Disposition")
	return body, disp, err
}

// DownloadStream opens a streaming download for a remote file or directory.
// The caller must close the returned reader.
func (c *AgentClient) DownloadStream(ctx context.Context, p string) (io.ReadCloser, string, error) {
	resp, err := c.doRequest(ctx, http.MethodGet, "/api/download?path="+url.QueryEscape(p), nil, nil)
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return nil, "", fmt.Errorf("download: %s %s", resp.Status, string(b))
	}
	return resp.Body, resp.Header.Get("Content-Disposition"), nil
}

// UploadStream streams r as a file named filename into dir on the agent.
func (c *AgentClient) UploadStream(ctx context.Context, dir, filename string, r io.Reader) error {
	if filename == "" {
		return fmt.Errorf("upload filename is required")
	}
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	writeErrCh := make(chan error, 1)
	go func() {
		fw, err := mw.CreateFormFile("file", filename)
		if err == nil {
			_, err = io.Copy(fw, r)
		}
		if cerr := mw.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = pw.CloseWithError(err)
		} else {
			_ = pw.Close()
		}
		writeErrCh <- err
	}()

	resp, err := c.doRequest(ctx, http.MethodPost, "/api/upload?path="+url.QueryEscape(dir),
		map[string]string{headerContentType: mw.FormDataContentType()}, pr)
	if err != nil {
		_ = pr.CloseWithError(err)
		if werr := <-writeErrCh; werr != nil {
			logging.Debugf("upload writer: %v", werr)
		}
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		_ = pr.CloseWithError(fmt.Errorf("upload failed"))
		if werr := <-writeErrCh; werr != nil {
			logging.Debugf("upload writer: %v", werr)
		}
		return fmt.Errorf("upload: %s %s", resp.Status, string(b))
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	if werr := <-writeErrCh; werr != nil {
		return fmt.Errorf("upload: %w", werr)
	}
	return nil
}

func (c *AgentClient) UploadFile(ctx context.Context, dir, localPath string) error {
	f, err := os.Open(localPath)
	if err != nil {
		return fmt.Errorf("open local file: %w", err)
	}
	defer func() { _ = f.Close() }()
	return c.UploadStream(ctx, dir, filepath.Base(localPath), f)
}

func (c *AgentClient) WriteFile(ctx context.Context, p string, data []byte) error {
	resp, err := c.doRequest(ctx, http.MethodPut, "/api/edit?path="+url.QueryEscape(p), nil, bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("write: %s %s", resp.Status, string(b))
	}
	return nil
}

// SetForceRW asks the running agent to force read-write mode (or clear the
// override) for its file API.
func (c *AgentClient) SetForceRW(ctx context.Context, force bool) error {
	payload, err := json.Marshal(struct {
		ForceRW bool `json:"forceRW"`
	}{ForceRW: force})
	if err != nil {
		return fmt.Errorf("encode mode request: %w", err)
	}
	resp, err := c.doRequest(ctx, http.MethodPost, "/api/mode",
		map[string]string{headerContentType: contentTypeJSON}, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("set agent read-write mode: %s", formatAgentError(resp.Status, b))
	}
	return nil
}

// SpaceInfo reports disk space usage for the mounted PVC in bytes.
type SpaceInfo struct {
	Used  uint64 `json:"used"`
	Total uint64 `json:"total"`
	Free  uint64 `json:"free"`
}

func (c *AgentClient) GetSpace(ctx context.Context) (*SpaceInfo, error) {
	resp, err := c.doRequest(ctx, http.MethodGet, "/api/space", nil, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("get space: %s", formatAgentError(resp.Status, b))
	}
	var info SpaceInfo
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return nil, fmt.Errorf("decode space: %w", err)
	}
	return &info, nil
}

// Chmod changes permissions on a file or directory using an octal mode
// such as "755" or "0644".
func (c *AgentClient) Chmod(ctx context.Context, p, mode string) error {
	if p == "" {
		return fmt.Errorf("path is required")
	}
	mode = strings.TrimSpace(mode)
	if mode == "" {
		return fmt.Errorf("mode is required")
	}
	parsed, err := strconv.ParseUint(mode, 8, 32)
	if err != nil || parsed > 0o777 {
		return fmt.Errorf("invalid mode %q (expected octal permissions, e.g. 755 or 0644)", mode)
	}
	payload, err := json.Marshal(struct {
		Mode string `json:"mode"`
	}{Mode: mode})
	if err != nil {
		return fmt.Errorf("encode chmod request: %w", err)
	}
	resp, err := c.doRequest(ctx, http.MethodPost, "/api/chmod?path="+url.QueryEscape(p),
		map[string]string{headerContentType: contentTypeJSON}, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("chmod %q: %s", p, formatAgentError(resp.Status, b))
	}
	return nil
}

// Chown changes ownership of a file or directory. A gid of -1 leaves the
// group unchanged.
func (c *AgentClient) Chown(ctx context.Context, p string, uid, gid int) error {
	if p == "" {
		return fmt.Errorf("path is required")
	}
	if uid < 0 || gid < -1 {
		return fmt.Errorf("invalid ownership: uid=%d gid=%d", uid, gid)
	}
	payload, err := json.Marshal(struct {
		UID int `json:"uid"`
		GID int `json:"gid"`
	}{UID: uid, GID: gid})
	if err != nil {
		return fmt.Errorf("encode chown request: %w", err)
	}
	resp, err := c.doRequest(ctx, http.MethodPost, "/api/chown?path="+url.QueryEscape(p),
		map[string]string{headerContentType: contentTypeJSON}, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("chown %q: %s", p, formatAgentError(resp.Status, b))
	}
	return nil
}

// Mkdir creates a directory (and missing parents) on the mounted PVC.
func (c *AgentClient) Mkdir(ctx context.Context, p string) error {
	if p == "" {
		return fmt.Errorf("directory path is required")
	}
	resp, err := c.doRequest(ctx, http.MethodPost, "/api/mkdir?path="+url.QueryEscape(p), nil, nil)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("mkdir %q: %s", p, formatAgentError(resp.Status, b))
	}
	return nil
}

// RemovePath deletes a file or directory (recursively) from the mounted PVC.
func (c *AgentClient) RemovePath(ctx context.Context, p string) error {
	if p == "" || path.Clean("/"+p) == "/" {
		return fmt.Errorf("refusing to delete root path %q", p)
	}
	resp, err := c.doRequest(ctx, http.MethodDelete, "/api/files?path="+url.QueryEscape(p), nil, nil)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("delete %q: %s", p, formatAgentError(resp.Status, b))
	}
	return nil
}

// RenamePath renames or moves a file or directory on the mounted PVC.
func (c *AgentClient) RenamePath(ctx context.Context, from, to string) error {
	if from == "" || to == "" || path.Clean("/"+from) == "/" || path.Clean("/"+to) == "/" {
		return fmt.Errorf("invalid rename paths: from %q to %q", from, to)
	}
	payload, err := json.Marshal(struct {
		From string `json:"from"`
		To   string `json:"to"`
	}{From: from, To: to})
	if err != nil {
		return fmt.Errorf("encode rename request: %w", err)
	}
	resp, err := c.doRequest(ctx, http.MethodPost, "/api/rename",
		map[string]string{headerContentType: contentTypeJSON}, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("rename %q to %q: %s", from, to, formatAgentError(resp.Status, b))
	}
	return nil
}

// formatAgentError extracts the agent's JSON error message when present.
func formatAgentError(status string, body []byte) string {
	msg := strings.TrimSpace(string(body))
	var payload struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &payload) == nil && payload.Error != "" {
		msg = payload.Error
	}
	if msg == "" {
		return status
	}
	return fmt.Sprintf("%s: %s", status, msg)
}

func (c *AgentClient) Close() {
	if c.stopCh != nil {
		close(c.stopCh)
	}
}
