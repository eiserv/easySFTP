package uploader

import (
	"math/rand/v2"
	"time"
)

// maxRetryBackoff caps a single wait before jitter. Without it the doubling
// had no ceiling: retries: 12 waited 34 minutes before its last attempt alone,
// 15 waited about 9 hours, past the 6-hour limit of a GitHub-hosted job, and
// from retry 35 the shift overflowed into a negative duration that would make
// rand.Int64N panic. A minute is past any outage a retry is meant to ride out
// and keeps the worst case of the largest allowed retries value
// (config.MaxRetries) bounded in minutes. See issue #323.
const maxRetryBackoff = time.Minute

// retryBackoff is exponential backoff, capped at maxRetryBackoff, with up to
// 25 percent positive jitter. The retry number starts at one. Positive jitter
// keeps the established minimum delay while ensuring workers and concurrent
// jobs which lost the same server do not all retry on the same second
// boundary.
func retryBackoff(retry int) time.Duration {
	retry = max(retry, 1)
	base := maxRetryBackoff
	// 1<<6 seconds is the first doubling past the cap; checking the exponent
	// first is what keeps the shift from overflowing.
	if retry <= 6 {
		base = min(time.Duration(1<<(retry-1))*time.Second, maxRetryBackoff)
	}
	jitterWindow := base / 4
	return base + time.Duration(rand.Int64N(int64(jitterWindow)+1))
}
