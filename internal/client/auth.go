package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
)

const maxErrorBodyBytes = 512

// tokenSource caches the bearer token. Concurrent callers share a single login.
type tokenSource struct {
	mu      sync.Mutex
	current string
	login   func(ctx context.Context) (string, error)
}

func (s *tokenSource) token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current != "" {
		return s.current, nil
	}
	tok, err := s.login(ctx)
	if err != nil {
		return "", err
	}
	s.current = tok
	return tok, nil
}

// invalidate drops the cached token unless another caller has already replaced it.
func (s *tokenSource) invalidate(stale string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == stale {
		s.current = ""
	}
}

// newLogin returns a function that obtains a token from the v1 accessTokens API.
// The go-sdk request models have no skipForcePasswordChange field, which clusters
// that still require a password change (for example fresh NGCE deployments) need.
func newLogin(hc *http.Client, host string, cfg Config) func(ctx context.Context) (string, error) {
	endpoint := "https://" + host + "/irisservices/api/v1/public/accessTokens"
	return func(ctx context.Context) (string, error) {
		body, err := json.Marshal(map[string]any{
			"username":                cfg.ClusterUsername,
			"password":                cfg.ClusterPassword,
			"domain":                  cfg.ClusterDomain,
			"skipForcePasswordChange": true,
		})
		if err != nil {
			return "", fmt.Errorf("encoding login request: %w", err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return "", fmt.Errorf("building login request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")

		resp, err := hc.Do(req)
		if err != nil {
			return "", fmt.Errorf("logging in to Cohesity cluster %s: %w", host, err)
		}
		defer resp.Body.Close()

		respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return "", fmt.Errorf("reading login response from %s: %w", host, err)
		}
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
			err := fmt.Errorf("logging in to Cohesity cluster %s as %q (domain %q): HTTP %d: %s",
				host, cfg.ClusterUsername, cfg.ClusterDomain, resp.StatusCode, truncate(respBody))
			if resp.StatusCode < http.StatusInternalServerError {
				err = permanentError{err}
			}
			return "", err
		}

		var parsed struct {
			AccessToken string `json:"accessToken"`
		}
		if err := json.Unmarshal(respBody, &parsed); err != nil {
			return "", permanentError{fmt.Errorf("decoding login response from %s: %w", host, err)}
		}
		if parsed.AccessToken == "" {
			return "", permanentError{fmt.Errorf("login response from %s contained no access token", host)}
		}
		return parsed.AccessToken, nil
	}
}

// authTransport adds the bearer token and, on a 401, logs in again and retries once.
type authTransport struct {
	base   http.RoundTripper
	tokens *tokenSource
}

func (t *authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	tok, err := t.tokens.token(req.Context())
	if err != nil {
		return nil, err
	}
	resp, err := t.base.RoundTrip(withBearer(req, tok))
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		return resp, err
	}

	retry, ok := rewind(req)
	if !ok {
		return resp, nil
	}
	drain(resp)
	t.tokens.invalidate(tok)
	if tok, err = t.tokens.token(req.Context()); err != nil {
		return nil, err
	}
	return t.base.RoundTrip(withBearer(retry, tok))
}

func withBearer(req *http.Request, tok string) *http.Request {
	r := req.Clone(req.Context())
	r.Header.Set("Authorization", "Bearer "+tok)
	return r
}

// rewind returns a copy of req that can be sent again, or false if its body cannot be replayed.
func rewind(req *http.Request) (*http.Request, bool) {
	if req.Body == nil || req.Body == http.NoBody {
		return req, true
	}
	if req.GetBody == nil {
		return nil, false
	}
	body, err := req.GetBody()
	if err != nil {
		return nil, false
	}
	r := req.Clone(req.Context())
	r.Body = body
	return r, true
}

func drain(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
}

func truncate(b []byte) string {
	if len(b) > maxErrorBodyBytes {
		return string(b[:maxErrorBodyBytes]) + "..."
	}
	return string(b)
}
