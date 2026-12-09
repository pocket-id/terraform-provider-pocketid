package client

import (
	"context"
	"testing"
	"time"
)

// Tests don't wait out the retry backoff
func init() {
	waitBeforeRetry = func(ctx context.Context, _ time.Duration) error {
		return ctx.Err()
	}
}

// RecordRetryWaits records the backoffs the client waits before retrying until the test ends
func RecordRetryWaits(t *testing.T) *[]time.Duration {
	waits := &[]time.Duration{}
	original := waitBeforeRetry
	waitBeforeRetry = func(ctx context.Context, backoff time.Duration) error {
		*waits = append(*waits, backoff)
		return ctx.Err()
	}
	t.Cleanup(func() { waitBeforeRetry = original })
	return waits
}
