package runtime

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pierskarsenbarg/pulumi-openapi-provider/pkg/config"
)

func fastRetries(t *testing.T) {
	t.Helper()
	orig := retryPolicy
	retryPolicy = retryConfig{MaxRetries: 3, InitialDelay: time.Millisecond, MaxDelay: 5 * time.Millisecond, MaxRetryAfter: 5 * time.Millisecond}
	t.Cleanup(func() { retryPolicy = orig })
}

// statusSequence serves the given statuses in order, then 200 with an empty JSON object.
func statusSequence(t *testing.T, statuses ...int) (*httptest.Server, *atomic.Int32, *[]string) {
	t.Helper()
	var calls atomic.Int32
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		n := int(calls.Add(1)) - 1
		if n < len(statuses) {
			w.WriteHeader(statuses[n])
			_, _ = w.Write([]byte("busy"))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &calls, &bodies
}

func newTestCrud(url string) *crudClient {
	return &crudClient{cfg: config.New(nil, url, nil, "", nil, "")}
}

func TestDo_RetriesServiceUnavailable(t *testing.T) {
	fastRetries(t)
	srv, calls, _ := statusSequence(t, http.StatusServiceUnavailable)

	if _, err := newTestCrud(srv.URL).requestNoBody(t.Context(), http.MethodGet, "/x"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("calls = %d, want 2", got)
	}
}

func TestDo_RetryReplaysBody(t *testing.T) {
	fastRetries(t)
	srv, _, bodies := statusSequence(t, http.StatusTooManyRequests)

	if _, err := newTestCrud(srv.URL).request(t.Context(), http.MethodPost, "/x", map[string]any{"name": "a"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(*bodies) != 2 || (*bodies)[0] != (*bodies)[1] || (*bodies)[1] == "" {
		t.Errorf("bodies = %q, want the same non-empty body twice", *bodies)
	}
}

func TestDo_BadGatewayNotRetriedForPost(t *testing.T) {
	fastRetries(t)
	srv, calls, _ := statusSequence(t, http.StatusBadGateway)

	_, err := newTestCrud(srv.URL).request(t.Context(), http.MethodPost, "/x", map[string]any{"name": "a"})
	if err == nil || !strings.HasPrefix(err.Error(), "HTTP 502:") {
		t.Fatalf("expected HTTP 502 error, got: %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("calls = %d, want 1", got)
	}
}

func TestDo_BadGatewayRetriedForGet(t *testing.T) {
	fastRetries(t)
	srv, calls, _ := statusSequence(t, http.StatusBadGateway)

	if _, err := newTestCrud(srv.URL).requestNoBody(t.Context(), http.MethodGet, "/x"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("calls = %d, want 2", got)
	}
}

func TestDo_GivesUpAfterMaxRetries(t *testing.T) {
	fastRetries(t)
	srv, calls, _ := statusSequence(t, 503, 503, 503, 503, 503)

	_, err := newTestCrud(srv.URL).requestNoBody(t.Context(), http.MethodGet, "/x")
	if err == nil || !strings.Contains(err.Error(), "HTTP 503 after 4 attempts") {
		t.Fatalf("expected attempt count in error, got: %v", err)
	}
	if got := calls.Load(); got != 4 {
		t.Errorf("calls = %d, want 4", got)
	}
}

func TestDo_InternalServerErrorNotRetried(t *testing.T) {
	fastRetries(t)
	srv, calls, _ := statusSequence(t, http.StatusInternalServerError)

	if _, err := newTestCrud(srv.URL).requestNoBody(t.Context(), http.MethodGet, "/x"); err == nil {
		t.Fatal("expected error")
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("calls = %d, want 1", got)
	}
}

func TestDo_CancelStopsWaiting(t *testing.T) {
	orig := retryPolicy
	retryPolicy = retryConfig{MaxRetries: 3, InitialDelay: time.Minute, MaxDelay: time.Minute, MaxRetryAfter: time.Minute}
	t.Cleanup(func() { retryPolicy = orig })
	srv, _, _ := statusSequence(t, 503, 503)

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := newTestCrud(srv.URL).requestNoBody(ctx, http.MethodGet, "/x")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context deadline error, got: %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Error("retry wait was not interrupted by context cancellation")
	}
}

func TestDelay_UsesRetryAfter(t *testing.T) {
	r := retryConfig{MaxRetries: 3, InitialDelay: time.Second, MaxDelay: 30 * time.Second, MaxRetryAfter: 60 * time.Second}
	h := http.Header{}
	h.Set("Retry-After", "5")
	if got := r.delay(0, h); got != 5*time.Second {
		t.Errorf("delay = %v, want 5s", got)
	}
	h.Set("Retry-After", "600")
	if got := r.delay(0, h); got != 60*time.Second {
		t.Errorf("delay = %v, want capped 60s", got)
	}
}

func TestDelay_ExponentialBackoff(t *testing.T) {
	r := retryConfig{MaxRetries: 3, InitialDelay: time.Second, MaxDelay: 30 * time.Second, MaxRetryAfter: 60 * time.Second}
	for attempt, base := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second} {
		got := r.delay(attempt, http.Header{})
		if got < base || got > base+base/5 {
			t.Errorf("attempt %d: delay = %v, want between %v and %v", attempt, got, base, base+base/5)
		}
	}
	if got := r.delay(10, http.Header{}); got != 30*time.Second {
		t.Errorf("delay = %v, want capped 30s", got)
	}
}

func TestParseRetryAfter_HTTPDate(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	got, ok := parseRetryAfter(now.Add(10*time.Second).Format(http.TimeFormat), now)
	if !ok || got != 10*time.Second {
		t.Errorf("got %v, %v; want 10s, true", got, ok)
	}
	if _, ok := parseRetryAfter("soon", now); ok {
		t.Error("expected invalid value to be ignored")
	}
}
