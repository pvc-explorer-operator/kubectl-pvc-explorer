package commands

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
)

func sha256Reader(r io.Reader) (string, error) {
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func sha256File(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	return sha256Reader(f)
}

func remoteFileSHA256(ctx context.Context, ac cpAgent, p string) (string, error) {
	rc, _, err := ac.DownloadStream(ctx, cleanRemotePath(p))
	if err != nil {
		return "", err
	}
	defer func() { _ = rc.Close() }()
	return sha256Reader(rc)
}

func (o cpOptions) errWriter() io.Writer {
	if o.progressOut != nil {
		return o.progressOut
	}
	if o.out != nil {
		return o.out
	}
	return io.Discard
}

func verifyChecksums(opts cpOptions, srcDesc, dstDesc, srcHash, dstHash string) error {
	if srcHash == dstHash {
		return nil
	}
	_, _ = fmt.Fprintf(opts.errWriter(),
		"WARNING: checksum mismatch for %s -> %s: source sha256=%s, destination sha256=%s\n",
		srcDesc, dstDesc, srcHash, dstHash)
	return fmt.Errorf("checksum mismatch for %s -> %s", srcDesc, dstDesc)
}
