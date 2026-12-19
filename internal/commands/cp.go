package commands

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
)

type cpAgent interface {
	UploadFile(ctx context.Context, dir, localPath string) error
	UploadStream(ctx context.Context, dir, filename string, r io.Reader) error
	DownloadFile(ctx context.Context, p string) ([]byte, string, error)
	DownloadStream(ctx context.Context, p string) (io.ReadCloser, string, error)
	ListFiles(ctx context.Context, p string) (*client.ListResponse, error)
	Mkdir(ctx context.Context, p string) error
	Close()
}

type cpAgentFactory func(ctx context.Context, ns, name string) (cpAgent, error)

type cpOptions struct {
	recursive     bool
	checksum      bool
	concurrency   int
	out           io.Writer
	progress      bool
	progressOut   io.Writer
	progressGroup *progressGroup
}

func (o cpOptions) newProgress(label string, total int64) *progressBar {
	if !o.progress || total <= progressThreshold {
		return nil
	}
	if o.progressGroup != nil {
		return o.progressGroup.add(label, total)
	}
	out := o.progressOut
	if out == nil {
		out = o.out
	}
	if out == nil {
		return nil
	}
	return newProgressBar(out, label, total)
}

func NewCpCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	return newCpCmd(getK8s, nil)
}

func newCpCmd(getK8s func() (*client.K8sClient, error), factoryOverride cpAgentFactory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cp <src>... <dst>",
		Short: "Copy files between local and PVCExplorer",
		Long: `Copy files. Remote paths use the format <name>:<path>.
Multiple sources are supported (shell globs expand automatically) and are
transferred concurrently (--concurrency, default 4).
Remote source paths support shell-style glob patterns (*, ?, [...]).
All sources must share the same type (all local or all remote).
If destination is just an explorer name (no colon), uploads to root.
Use -r/--recursive to copy directories and their contents.

Examples:
  kubectl pvc cp production-data:/data/file.txt ./local-file.txt
  kubectl pvc cp ./local-file.txt production-data:/data/
  kubectl pvc cp production-data:/logs/*.log ./logs/
  kubectl pvc cp -r ./logs production-data:/data/
  kubectl pvc cp -r production-data:/data/logs ./logs
  kubectl pvc cp --checksum production-data:/data/file.txt backup-data:/backup/
  kubectl pvc cp production-data:/data/file.txt backup-data:/backup/
  kubectl pvc cp --concurrency 8 config/samples/* demo-cache -n demo`,
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)

			recursive, _ := cmd.Flags().GetBool("recursive")
			checksum, _ := cmd.Flags().GetBool("checksum")
			concurrency, _ := cmd.Flags().GetInt("concurrency")
			if concurrency < 1 {
				return fmt.Errorf("--concurrency must be at least 1, got %d", concurrency)
			}

			ctx, cancel, err := commandContext(cmd)
			if err != nil {
				return err
			}
			defer cancel()

			var k8s *client.K8sClient
			factory := factoryOverride
			if factory == nil {
				factory = func(ctx context.Context, _, name string) (cpAgent, error) {
					if k8s == nil {
						var err error
						k8s, err = getK8s()
						if err != nil {
							return nil, err
						}
					}
					return client.NewAgentClient(ctx, k8s, ns, name)
				}
			}
			return runCp(ctx, ns, args, cpOptions{
				recursive:   recursive,
				checksum:    checksum,
				concurrency: concurrency,
				out:         cmd.OutOrStdout(),
				progress:    isTerminalWriter(cmd.OutOrStdout()),
				progressOut: cmd.ErrOrStderr(),
			}, factory)
		},
	}
	cmd.Flags().BoolP("recursive", "r", false, "Copy directories recursively")
	cmd.Flags().Bool("checksum", false, "Verify transfers with SHA256 checksums")
	cmd.Flags().IntP("concurrency", "j", 4, "Maximum number of concurrent file transfers")
	return cmd
}

func runCp(ctx context.Context, ns string, args []string, opts cpOptions, factory cpAgentFactory) error {
	if opts.concurrency < 1 {
		opts.concurrency = 1
	}
	if opts.out == nil {
		opts.out = io.Discard
	}
	progressFellBackToOut := false
	if opts.progress && opts.progressOut == nil {
		opts.progressOut = opts.out
		progressFellBackToOut = true
	}
	if opts.concurrency > 1 {
		lockedOut := newLockedWriter(opts.out)
		opts.out = lockedOut
		if opts.progressOut != nil {
			if progressFellBackToOut {
				opts.progressOut = lockedOut
			} else {
				opts.progressOut = newLockedWriter(opts.progressOut)
			}
		}
	}
	sources, dst := args[:len(args)-1], args[len(args)-1]

	expandedSources, err := expandRemoteSources(ctx, ns, sources, factory)
	if err != nil {
		return err
	}
	sources = expandedSources

	if opts.progress && opts.concurrency > 1 && len(sources) > 1 {
		opts.progressGroup = newProgressGroup(opts.progressOut)
	}

	remoteSources := 0
	for _, s := range sources {
		if isRemote(s) {
			remoteSources++
		}
	}
	if remoteSources > 0 && remoteSources < len(sources) {
		for _, s := range sources {
			if !isRemote(s) {
				return fmt.Errorf("mixed source types: %q is not a remote path", s)
			}
		}
	}
	if remoteSources == len(sources) {
		if isRemote(dst) {
			if len(sources) > 1 {
				return multiRemoteCopy(ctx, ns, sources, dst, opts, factory)
			}
			return copyRemoteToRemote(ctx, ns, sources[0], dst, opts, factory)
		}
		return multiDownload(ctx, ns, sources, dst, opts, factory)
	}
	return multiUpload(ctx, ns, sources, dst, opts, factory)
}

func multiRemoteCopy(ctx context.Context, ns string, sources []string, dst string, opts cpOptions, factory cpAgentFactory) error {
	dstName, dstPath := parseRemote(dst)
	if dstName == "" {
		return fmt.Errorf("remote paths must be formatted as <name>:<path>")
	}
	cleanDst := cleanRemotePath(dstPath)
	isDir := strings.HasSuffix(dstPath, "/") || cleanDst == "/"
	if !isDir {
		ac, err := factory(ctx, ns, dstName)
		if err != nil {
			return fmt.Errorf("destination %s: %w", dstName, err)
		}
		dir, statErr := remoteIsDir(ctx, ac, cleanDst)
		ac.Close()
		if statErr != nil {
			return fmt.Errorf("destination %s:%s: %w", dstName, dstPath, statErr)
		}
		isDir = dir
	}
	if !isDir {
		return fmt.Errorf("destination %s must be an existing directory or end with / when copying multiple sources", dst)
	}
	return runInParallel(ctx, sources, opts.concurrency, func(src string) error {
		return copyRemoteToRemote(ctx, ns, src, dst, opts, factory)
	})
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func cleanRemotePath(p string) string {
	return path.Clean("/" + p)
}

func copyRemoteToRemote(ctx context.Context, ns, src, dst string, opts cpOptions, factory cpAgentFactory) error {
	srcName, srcPath := parseRemote(src)
	dstName, dstPath := parseRemote(dst)
	if srcName == "" || dstName == "" {
		return fmt.Errorf("remote paths must be formatted as <name>:<path>")
	}
	cleanSrc := cleanRemotePath(srcPath)
	cleanDst := cleanRemotePath(dstPath)

	srcAC, err := factory(ctx, ns, srcName)
	if err != nil {
		return fmt.Errorf("source %s: %w", srcName, err)
	}
	defer srcAC.Close()

	dstAC, err := factory(ctx, ns, dstName)
	if err != nil {
		return fmt.Errorf("destination %s: %w", dstName, err)
	}
	defer dstAC.Close()

	srcIsDir, err := remoteIsDir(ctx, srcAC, cleanSrc)
	if err != nil {
		return fmt.Errorf("source %s:%s: %w", srcName, srcPath, err)
	}
	if srcIsDir {
		return fmt.Errorf("source %s:%s is a directory (remote-to-remote directory copy is not supported)", srcName, srcPath)
	}

	dir := cleanDst
	filename := path.Base(cleanSrc)
	if !strings.HasSuffix(dstPath, "/") && cleanDst != "/" {
		dstIsDir, err := remoteIsDir(ctx, dstAC, cleanDst)
		if err != nil {
			return fmt.Errorf("destination %s:%s: %w", dstName, dstPath, err)
		}
		if !dstIsDir {
			dir = path.Dir(cleanDst)
			filename = path.Base(cleanDst)
		}
	}

	var total int64
	if opts.progress {
		total = remoteFileSize(ctx, srcAC, cleanSrc)
	}

	var srcHash string
	if opts.checksum {
		srcHash, err = remoteFileSHA256(ctx, srcAC, cleanSrc)
		if err != nil {
			return fmt.Errorf("checksum source %s:%s: %w", srcName, srcPath, err)
		}
	}

	rc, _, err := srcAC.DownloadStream(ctx, cleanSrc)
	if err != nil {
		return fmt.Errorf("download from source %s:%s: %w", srcName, srcPath, err)
	}
	defer rc.Close()

	counter := &countingReader{r: rc}
	var reader io.Reader = counter
	bar := opts.newProgress("Copying "+path.Base(cleanSrc), total)
	if bar != nil {
		reader = &progressReader{r: reader, bar: bar}
	}
	uploadErr := dstAC.UploadStream(ctx, dir, filename, reader)
	if bar != nil {
		bar.Finish()
	}
	if uploadErr != nil {
		return fmt.Errorf("upload to destination %s:%s: %w", dstName, dstPath, uploadErr)
	}
	target := path.Join(dir, filename)
	if opts.checksum {
		dstHash, err := remoteFileSHA256(ctx, dstAC, target)
		if err != nil {
			return fmt.Errorf("checksum destination %s:%s: %w", dstName, target, err)
		}
		if err := verifyChecksums(opts, srcName+":"+cleanSrc, dstName+":"+target, srcHash, dstHash); err != nil {
			return err
		}
	}
	fmt.Fprintf(opts.out, "Copied %s:%s -> %s:%s (%d bytes)\n", srcName, cleanSrc, dstName, target, counter.n)
	return nil
}

func isRemote(s string) bool {
	return strings.Contains(s, ":")
}

func parseRemote(s string) (name, path string) {
	parts := strings.SplitN(s, ":", 2)
	return parts[0], parts[1]
}

func multiDownload(ctx context.Context, ns string, sources []string, dst string, opts cpOptions, factory cpAgentFactory) error {
	if len(sources) > 1 && dst != "" && dst != "." {
		info, err := os.Stat(dst)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("destination %q must be an existing directory when copying multiple sources", dst)
		}
	}
	return runInParallel(ctx, sources, opts.concurrency, func(src string) error {
		return download(ctx, ns, src, dst, opts, factory)
	})
}

func download(ctx context.Context, ns, src, dst string, opts cpOptions, factory cpAgentFactory) error {
	name, p := parseRemote(src)

	ac, err := factory(ctx, ns, name)
	if err != nil {
		return err
	}
	defer ac.Close()

	isDir, err := remoteIsDir(ctx, ac, p)
	if err != nil {
		return err
	}
	if isDir {
		if !opts.recursive {
			return fmt.Errorf("%s:%s is a directory (use -r/--recursive to copy directories)", name, p)
		}
		return downloadDir(ctx, ac, name, p, dst, opts)
	}
	return downloadFile(ctx, ac, name, p, dst, opts)
}

func downloadFile(ctx context.Context, ac cpAgent, name, p, dst string, opts cpOptions) error {
	clean := cleanRemotePath(p)
	var total int64
	if opts.progress {
		total = remoteFileSize(ctx, ac, clean)
	}
	var srcHash string
	if opts.checksum {
		var err error
		srcHash, err = remoteFileSHA256(ctx, ac, clean)
		if err != nil {
			return fmt.Errorf("checksum source %s:%s: %w", name, clean, err)
		}
	}

	rc, _, err := ac.DownloadStream(ctx, clean)
	if err != nil {
		return err
	}
	defer rc.Close()

	out := dst
	if out == "" || out == "." {
		out = filepath.Base(clean)
	} else if info, staterr := os.Stat(out); staterr == nil && info.IsDir() {
		out = filepath.Join(out, filepath.Base(clean))
	}

	f, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("write local file: %w", err)
	}
	reader := io.Reader(rc)
	bar := opts.newProgress("Downloading "+filepath.Base(clean), total)
	if bar != nil {
		reader = &progressReader{r: reader, bar: bar}
	}
	n, copyErr := io.Copy(f, reader)
	if bar != nil {
		bar.Finish()
	}
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if opts.checksum {
		dstHash, err := sha256File(out)
		if err != nil {
			return fmt.Errorf("checksum destination %s: %w", out, err)
		}
		if err := verifyChecksums(opts, name+":"+clean, out, srcHash, dstHash); err != nil {
			return err
		}
	}
	fmt.Fprintf(opts.out, "Downloaded %s -> %s (%d bytes)\n", p, out, n)
	return nil
}

func downloadDir(ctx context.Context, ac cpAgent, name, p, dst string, opts cpOptions) error {
	data, _, err := ac.DownloadFile(ctx, p)
	if err != nil {
		return err
	}
	base := remoteBaseName(p)
	target := localDirTarget(dst, base)
	count, hashes, err := extractZip(data, target, opts.checksum)
	if err != nil {
		return fmt.Errorf("extract directory %s:%s: %w", name, p, err)
	}
	if opts.checksum {
		for rel, srcHash := range hashes {
			localPath := filepath.Join(target, filepath.FromSlash(rel))
			dstHash, err := sha256File(localPath)
			if err != nil {
				return fmt.Errorf("checksum destination %s: %w", localPath, err)
			}
			remotePath := joinRemote(cleanRemotePath(p), rel)
			if err := verifyChecksums(opts, name+":"+remotePath, localPath, srcHash, dstHash); err != nil {
				return err
			}
		}
	}
	fmt.Fprintf(opts.out, "Downloaded directory %s -> %s (%d files)\n", p, target, count)
	return nil
}

func remoteIsDir(ctx context.Context, ac cpAgent, p string) (bool, error) {
	clean := path.Clean("/" + p)
	if clean == "/" {
		return true, nil
	}
	listing, err := ac.ListFiles(ctx, path.Dir(clean))
	if err != nil {
		// Listing the parent can fail for files/missing paths; let the
		// download attempt report a clear error.
		return false, nil
	}
	base := path.Base(clean)
	for _, entry := range listing.Entries {
		if entry.Name == base {
			return entry.IsDir, nil
		}
	}
	return false, nil
}

func remoteBaseName(p string) string {
	clean := path.Clean("/" + p)
	if clean == "/" {
		return ""
	}
	return path.Base(clean)
}

func remoteFileSize(ctx context.Context, ac cpAgent, p string) int64 {
	clean := cleanRemotePath(p)
	listing, err := ac.ListFiles(ctx, path.Dir(clean))
	if err != nil {
		return 0
	}
	base := path.Base(clean)
	for _, entry := range listing.Entries {
		if entry.Name == base && !entry.IsDir {
			return entry.Size
		}
	}
	return 0
}

func localDirTarget(dst, base string) string {
	if dst == "" || dst == "." {
		if base == "" {
			return "."
		}
		return base
	}
	if info, err := os.Stat(dst); err == nil && info.IsDir() {
		if base == "" {
			return dst
		}
		return filepath.Join(dst, base)
	}
	return dst
}

func extractZip(data []byte, dest string, collectHashes bool) (int, map[string]string, error) {
	hashes := map[string]string{}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return 0, hashes, fmt.Errorf("open zip archive: %w", err)
	}
	if err := os.MkdirAll(dest, 0755); err != nil {
		return 0, hashes, err
	}
	sep := string(filepath.Separator)
	count := 0
	for _, f := range zr.File {
		clean := filepath.Clean(filepath.FromSlash(f.Name))
		if clean == "." {
			continue
		}
		if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+sep) {
			return count, hashes, fmt.Errorf("invalid archive entry %q", f.Name)
		}
		target := filepath.Join(dest, clean)
		rel, err := filepath.Rel(dest, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+sep) {
			return count, hashes, fmt.Errorf("invalid archive entry %q", f.Name)
		}
		perm := f.Mode().Perm()
		if f.FileInfo().IsDir() {
			if perm == 0 {
				perm = 0755
			}
			if err := os.MkdirAll(target, perm); err != nil {
				return count, hashes, err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return count, hashes, err
		}
		rc, err := f.Open()
		if err != nil {
			return count, hashes, err
		}
		if perm == 0 {
			perm = 0644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
		if err != nil {
			_ = rc.Close()
			return count, hashes, err
		}
		var w io.Writer = out
		hasher := sha256.New()
		if collectHashes {
			w = io.MultiWriter(out, hasher)
		}
		_, copyErr := io.Copy(w, rc)
		closeErr := out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return count, hashes, copyErr
		}
		if closeErr != nil {
			return count, hashes, closeErr
		}
		_ = os.Chmod(target, perm)
		if collectHashes {
			hashes[filepath.ToSlash(clean)] = hex.EncodeToString(hasher.Sum(nil))
		}
		count++
	}
	return count, hashes, nil
}

func multiUpload(ctx context.Context, ns string, sources []string, dst string, opts cpOptions, factory cpAgentFactory) error {
	name, p := "", "/"
	if isRemote(dst) {
		name, p = parseRemote(dst)
	} else if dst != "" {
		// bare explorer name — upload to root
		name = dst
	}
	if p == "" {
		p = "/"
	}
	return runInParallel(ctx, sources, opts.concurrency, func(src string) error {
		if isRemote(src) {
			return fmt.Errorf("mixed source types: %q is a remote path", src)
		}
		return upload(ctx, ns, src, name, p, opts, factory)
	})
}

func upload(ctx context.Context, ns, src, name, dir string, opts cpOptions, factory cpAgentFactory) error {
	info, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("stat local file: %w", err)
	}
	if info.IsDir() && !opts.recursive {
		return fmt.Errorf("%s is a directory (use -r/--recursive to copy directories)", src)
	}

	ac, err := factory(ctx, ns, name)
	if err != nil {
		return err
	}
	defer ac.Close()

	if !info.IsDir() {
		if err := uploadLocalFile(ctx, ac, name, dir, src, dir, opts); err != nil {
			return err
		}
		return nil
	}

	targetRoot := joinRemote(dir, filepath.Base(filepath.Clean(src)))
	return filepath.WalkDir(src, func(localPath string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, localPath)
		if err != nil {
			return err
		}
		remotePath := targetRoot
		if rel != "." {
			remotePath = joinRemote(targetRoot, filepath.ToSlash(rel))
		}
		if d.IsDir() {
			return ac.Mkdir(ctx, remotePath)
		}
		return uploadLocalFile(ctx, ac, name, path.Dir(remotePath), localPath, remotePath, opts)
	})
}

func uploadLocalFile(ctx context.Context, ac cpAgent, name, dir, localPath, display string, opts cpOptions) error {
	file, err := os.Open(localPath)
	if err != nil {
		return fmt.Errorf("open local file: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("stat local file: %w", err)
	}
	var srcHash string
	if opts.checksum {
		srcHash, err = sha256File(localPath)
		if err != nil {
			return fmt.Errorf("checksum source %s: %w", localPath, err)
		}
	}

	reader := io.Reader(file)
	bar := opts.newProgress("Uploading "+filepath.Base(localPath), info.Size())
	if bar != nil {
		reader = &progressReader{r: reader, bar: bar}
	}
	uploadErr := ac.UploadStream(ctx, dir, filepath.Base(localPath), reader)
	if bar != nil {
		bar.Finish()
	}
	if uploadErr != nil {
		return uploadErr
	}
	if opts.checksum {
		remotePath := path.Join(cleanRemotePath(dir), filepath.Base(localPath))
		dstHash, err := remoteFileSHA256(ctx, ac, remotePath)
		if err != nil {
			return fmt.Errorf("checksum destination %s:%s: %w", name, remotePath, err)
		}
		if err := verifyChecksums(opts, localPath, name+":"+remotePath, srcHash, dstHash); err != nil {
			return err
		}
	}
	fmt.Fprintf(opts.out, "Uploaded %s -> %s:%s\n", localPath, name, display)
	return nil
}

func joinRemote(base, rel string) string {
	if base == "" {
		base = "/"
	}
	return path.Join(base, rel)
}
