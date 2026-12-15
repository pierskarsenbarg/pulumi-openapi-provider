package runtime

import (
	"context"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"
)

type retryConfig struct {
	MaxRetries    int
	InitialDelay  time.Duration
	MaxDelay      time.Duration
	MaxRetryAfter time.Duration
}

var retryPolicy = retryConfig{
	MaxRetries:    3,
	InitialDelay:  time.Second,
	MaxDelay:      30 * time.Second,
	MaxRetryAfter: 60 * time.Second,
}

// shouldRetry reports whether a response is transient. 502/504 may mean the request reached
// the API, so they are only retried for idempotent methods to avoid duplicate creates.
func shouldRetry(method string, status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return true
	case http.StatusBadGateway, http.StatusGatewayTimeout:
		return method == http.MethodGet || method == http.MethodPut || method == http.MethodDelete
	}
	return false
}

// delay returns how long to wait before retry number attempt (0-based).
func (r retryConfig) delay(attempt int, h http.Header) time.Duration {
	if d, ok := parseRetryAfter(h.Get("Retry-After"), time.Now()); ok {
		return min(d, r.MaxRetryAfter)
	}
	d := r.InitialDelay << attempt // doubles each retry: 1s, 2s, 4s
	if d <= 0 || d > r.MaxDelay {
		d = r.MaxDelay
	}
	jitter := time.Duration(rand.Int64N(int64(d)/5 + 1)) //nolint:gosec // jitter, not security-sensitive
	return min(d+jitter, r.MaxDelay)
}

func parseRetryAfter(v string, now time.Time) (time.Duration, bool) {
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs < 0 {
			return 0, false
		}
		return time.Duration(secs) * time.Second, true
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(t.Sub(now), 0), true
	}
	return 0, false
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// drainAndClose lets the connection be reused before the next attempt.
func drainAndClose(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10)) // 64 KiB
	_ = resp.Body.Close()
}

// rewind returns a copy of req with a fresh body, ready to be sent again.
func rewind(req *http.Request) (*http.Request, error) {
	next := req.Clone(req.Context())
	if req.GetBody != nil {
		body, err := req.GetBody()
		if err != nil {
			return nil, err
		}
		next.Body = body
	}
	return next, nil
}
