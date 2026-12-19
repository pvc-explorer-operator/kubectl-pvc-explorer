package client

import (
	"context"
	"time"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/logging"
)

// retry runs fn up to the configured number of attempts with exponential
// backoff, retrying only transient errors.
func (c *K8sClient) retry(ctx context.Context, fn func() error) error {
	attempts := retryAttempts(c.retries)
	base := retryBaseDelay(c.retryDelay)
	var err error
	for attempt := 1; attempt <= attempts; attempt++ {
		start := time.Now()
		err = fn()
		if err == nil {
			logging.Debugf("kubernetes request succeeded attempt=%d/%d duration=%s",
				attempt, attempts, time.Since(start))
			return nil
		}
		logging.Debugf("kubernetes request failed attempt=%d/%d error=%v duration=%s",
			attempt, attempts, err, time.Since(start))
		if attempt == attempts || !isRetryableError(err) {
			return err
		}
		if waitErr := waitRetry(ctx, base, attempt); waitErr != nil {
			return err
		}
	}
	return err
}

// SetRetries configures the maximum number of attempts for transient
// Kubernetes and agent API failures. Values below 1 disable retries.
func (c *K8sClient) SetRetries(n int) {
	c.retries = n
}
