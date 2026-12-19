package client

import "context"

// retry runs fn up to the configured number of attempts with exponential
// backoff, retrying only transient errors.
func (c *K8sClient) retry(ctx context.Context, fn func() error) error {
	attempts := retryAttempts(c.retries)
	base := retryBaseDelay(c.retryDelay)
	var err error
	for attempt := 1; attempt <= attempts; attempt++ {
		if err = fn(); err == nil {
			return nil
		}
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
