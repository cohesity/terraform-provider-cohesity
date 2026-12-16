package client

import (
	"net/http"
	"time"

	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// retryTransport retries GET and HEAD requests on network errors and transient
// server responses. Other methods are never retried because they may not be idempotent.
// Login and certificate failures are never retried: repeating a rejected login can lock the account.
type retryTransport struct {
	base     http.RoundTripper
	attempts int
	delay    func(attempt int) time.Duration
}

func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		return t.base.RoundTrip(req)
	}
	ctx := req.Context()
	for attempt := 1; ; attempt++ {
		resp, err := t.base.RoundTrip(req)
		if attempt >= t.attempts || ctx.Err() != nil || !retryable(resp, err) {
			return resp, err
		}
		if resp != nil {
			drain(resp)
		}
		tflog.Debug(ctx, "Retrying Cohesity API request", map[string]any{
			"method": req.Method, "path": req.URL.Path, "attempt": attempt + 1,
		})
		timer := time.NewTimer(t.delay(attempt))
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

func retryable(resp *http.Response, err error) bool {
	if err != nil {
		return !isPermanent(err)
	}
	switch resp.StatusCode {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// loggingTransport logs method, path, status and duration at debug level.
// Headers and bodies are never logged because they carry credentials.
type loggingTransport struct {
	base http.RoundTripper
}

func (t *loggingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	start := time.Now()
	resp, err := t.base.RoundTrip(req)
	fields := map[string]any{
		"method":      req.Method,
		"path":        req.URL.Path,
		"duration_ms": time.Since(start).Milliseconds(),
	}
	if err != nil {
		fields["error"] = err.Error()
	} else {
		fields["status"] = resp.StatusCode
	}
	tflog.Debug(req.Context(), "Cohesity API request", fields)
	return resp, err
}
