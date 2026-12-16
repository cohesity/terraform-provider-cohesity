package client

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cohesity/go-sdk/v2/client/platform"
	"github.com/cohesity/go-sdk/v2/client/syslog"
	"github.com/cohesity/go-sdk/v2/models"
)

const loginPath = "/irisservices/api/v1/public/accessTokens"

// fakeCluster is a TLS server that issues tokens tok-1, tok-2, ... and routes other requests to api.
type fakeCluster struct {
	*httptest.Server
	logins        atomic.Int32 // successful logins
	loginAttempts atomic.Int32
	loginBody     atomic.Value // map[string]any
	loginCode     int
	api           http.HandlerFunc
}

func newFakeCluster(t *testing.T, api http.HandlerFunc) *fakeCluster {
	t.Helper()
	fc := &fakeCluster{api: api, loginCode: http.StatusCreated}
	fc.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != loginPath {
			fc.api(w, r)
			return
		}
		fc.loginAttempts.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		fc.loginBody.Store(body)
		if fc.loginCode != http.StatusCreated {
			w.WriteHeader(fc.loginCode)
			_, _ = io.WriteString(w, `{"message":"invalid credentials"}`)
			return
		}
		n := fc.logins.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"accessToken":"tok-%d","tokenType":"Bearer"}`, n)
	}))
	t.Cleanup(fc.Close)
	return fc
}

func (fc *fakeCluster) caPEM() string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: fc.Certificate().Raw}))
}

func (fc *fakeCluster) config() Config {
	return Config{
		ClusterVIP:      strings.TrimPrefix(fc.URL, "https://"),
		ClusterUsername: "admin",
		ClusterPassword: "s3cret",
		ClusterDomain:   "LOCAL",
		CACertificate:   fc.caPEM(),
	}
}

func newTestClient(t *testing.T, cfg Config) *Client {
	t.Helper()
	orig := retryDelay
	retryDelay = func(int) time.Duration { return time.Millisecond }
	t.Cleanup(func() { retryDelay = orig })
	c, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %s", err)
	}
	return c
}

func jsonOK(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func getCluster(c *Client) error {
	_, err := c.V2.Platform.GetCluster(platform.NewGetClusterParamsWithContext(context.Background()), nil)
	return err
}

func TestClient_logsInOnceAndReusesToken(t *testing.T) {
	var auths sync.Map
	fc := newFakeCluster(t, func(w http.ResponseWriter, r *http.Request) {
		auths.Store(r.Header.Get("Authorization"), true)
		if r.URL.Path != "/v2/clusters" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		jsonOK(w, http.StatusOK, `{"name":"c1"}`)
	})
	c := newTestClient(t, fc.config())

	if got := fc.logins.Load(); got != 0 {
		t.Fatalf("New logged in %d times, want 0 (login must be lazy)", got)
	}

	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := getCluster(c); err != nil {
				t.Errorf("GetCluster: %s", err)
			}
		}()
	}
	wg.Wait()

	if got := fc.logins.Load(); got != 1 {
		t.Errorf("logins = %d, want 1", got)
	}
	auths.Range(func(k, _ any) bool {
		if k != "Bearer tok-1" {
			t.Errorf("unexpected Authorization header %q", k)
		}
		return true
	})

	body, _ := fc.loginBody.Load().(map[string]any)
	want := map[string]any{"username": "admin", "password": "s3cret", "domain": "LOCAL", "skipForcePasswordChange": true}
	for k, v := range want {
		if body[k] != v {
			t.Errorf("login body %s = %v, want %v", k, body[k], v)
		}
	}
}

func TestClient_reloginOn401RetriesPOSTWithBody(t *testing.T) {
	var calls atomic.Int32
	fc := newFakeCluster(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		b, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(b), `"name":"s1"`) {
			t.Errorf("request body not replayed: %q", b)
		}
		if r.Header.Get("Authorization") == "Bearer tok-1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		jsonOK(w, http.StatusCreated, `{"id":7,"name":"s1"}`)
	})
	c := newTestClient(t, fc.config())

	name := "s1"
	resp, err := c.V2.Syslog.AddSyslogServer(syslog.NewAddSyslogServerParamsWithContext(context.Background()).
		WithBody(&models.SyslogServer{Name: &name}), nil)
	if err != nil {
		t.Fatalf("AddSyslogServer: %s", err)
	}
	if resp.Payload.ID == nil || *resp.Payload.ID != 7 {
		t.Errorf("unexpected payload %+v", resp.Payload)
	}
	if calls.Load() != 2 || fc.logins.Load() != 2 {
		t.Errorf("calls = %d, logins = %d, want 2 and 2", calls.Load(), fc.logins.Load())
	}
}

func TestClient_persistent401DoesNotLoop(t *testing.T) {
	var calls atomic.Int32
	fc := newFakeCluster(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	})
	c := newTestClient(t, fc.config())

	if err := getCluster(c); err == nil {
		t.Fatal("expected an error")
	}
	if calls.Load() != 2 {
		t.Errorf("calls = %d, want 2 (one retry after re-login)", calls.Load())
	}
}

func TestClient_loginFailure(t *testing.T) {
	fc := newFakeCluster(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("API must not be called when login fails")
	})
	fc.loginCode = http.StatusUnauthorized
	c := newTestClient(t, fc.config())

	err := getCluster(c)
	if err == nil {
		t.Fatal("expected an error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "HTTP 401") || !strings.Contains(msg, "invalid credentials") {
		t.Errorf("error should explain the login failure, got: %s", msg)
	}
	if strings.Contains(msg, "s3cret") {
		t.Errorf("error leaks the password: %s", msg)
	}
	if got := fc.loginAttempts.Load(); got != 1 {
		t.Errorf("login attempts = %d, want 1 (a rejected login must not be retried; it can lock the account)", got)
	}
}

func TestClient_retriesGETWhenLoginUnavailable(t *testing.T) {
	fc := newFakeCluster(t, func(w http.ResponseWriter, r *http.Request) {
		jsonOK(w, http.StatusOK, `{}`)
	})
	fc.loginCode = http.StatusServiceUnavailable
	c := newTestClient(t, fc.config())

	if err := getCluster(c); err == nil {
		t.Fatal("expected an error")
	}
	if got := fc.loginAttempts.Load(); got != maxGetAttempts {
		t.Errorf("login attempts = %d, want %d (a 503 during login is transient)", got, maxGetAttempts)
	}
}

func TestClient_retriesGETOnTransientErrors(t *testing.T) {
	var calls atomic.Int32
	fc := newFakeCluster(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		jsonOK(w, http.StatusOK, `{}`)
	})
	c := newTestClient(t, fc.config())

	if err := getCluster(c); err != nil {
		t.Fatalf("GetCluster: %s", err)
	}
	if calls.Load() != 3 {
		t.Errorf("calls = %d, want 3", calls.Load())
	}
}

func TestClient_doesNotRetryPOST(t *testing.T) {
	var calls atomic.Int32
	fc := newFakeCluster(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	c := newTestClient(t, fc.config())

	_, err := c.V2.Syslog.AddSyslogServer(syslog.NewAddSyslogServerParamsWithContext(context.Background()).
		WithBody(&models.SyslogServer{}), nil)
	if err == nil {
		t.Fatal("expected an error")
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d, want 1", calls.Load())
	}
}

func TestClient_contextCancellation(t *testing.T) {
	release := make(chan struct{})
	fc := newFakeCluster(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	defer close(release)
	c := newTestClient(t, fc.config())

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := c.V2.Platform.GetCluster(platform.NewGetClusterParamsWithContext(ctx), nil)
	if err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline exceeded, got %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("cancellation took %s", time.Since(start))
	}
}

func TestClient_TLSVerification(t *testing.T) {
	fc := newFakeCluster(t, func(w http.ResponseWriter, r *http.Request) {
		jsonOK(w, http.StatusOK, `{}`)
	})

	t.Run("untrusted certificate is rejected", func(t *testing.T) {
		cfg := fc.config()
		cfg.CACertificate = ""
		err := getCluster(newTestClient(t, cfg))
		if err == nil || !strings.Contains(err.Error(), "certificate") {
			t.Fatalf("want certificate error, got %v", err)
		}
	})
	t.Run("ca_certificate is trusted", func(t *testing.T) {
		if err := getCluster(newTestClient(t, fc.config())); err != nil {
			t.Fatalf("GetCluster: %s", err)
		}
	})
	t.Run("insecure_skip_verify skips verification", func(t *testing.T) {
		cfg := fc.config()
		cfg.CACertificate = ""
		cfg.InsecureSkipVerify = true
		if err := getCluster(newTestClient(t, cfg)); err != nil {
			t.Fatalf("GetCluster: %s", err)
		}
	})
}

func TestAcceptStatus(t *testing.T) {
	fc := newFakeCluster(t, func(w http.ResponseWriter, r *http.Request) {
		jsonOK(w, http.StatusAccepted, `{"id":9,"name":"s1"}`)
	})
	c := newTestClient(t, fc.config())
	params := func() *syslog.AddSyslogServerParams {
		return syslog.NewAddSyslogServerParamsWithContext(context.Background()).WithBody(&models.SyslogServer{})
	}

	if _, err := c.V2.Syslog.AddSyslogServer(params(), nil); err == nil {
		t.Fatal("without AcceptStatus, a 202 should be reported as an error by the generated code")
	}
	resp, err := c.V2.Syslog.AddSyslogServer(params(), nil, AcceptStatus(http.StatusAccepted, http.StatusCreated))
	if err != nil {
		t.Fatalf("AddSyslogServer: %s", err)
	}
	if resp.Payload.ID == nil || *resp.Payload.ID != 9 {
		t.Errorf("payload not decoded: %+v", resp.Payload)
	}
}

func TestNew_invalidConfig(t *testing.T) {
	for name, cfg := range map[string]Config{
		"bad PEM":     {ClusterVIP: "10.0.0.1", CACertificate: "not a certificate"},
		"http scheme": {ClusterVIP: "http://10.0.0.1"},
		"empty host":  {ClusterVIP: "https://"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := New(cfg); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestHostFromVIP(t *testing.T) {
	for in, want := range map[string]string{
		"10.0.0.1":                 "10.0.0.1",
		" cluster.example.com ":    "cluster.example.com",
		"10.0.0.1:8443":            "10.0.0.1:8443",
		"https://10.0.0.1":         "10.0.0.1",
		"https://cluster:443/":     "cluster:443",
		"[2001:db8::1]:443":        "[2001:db8::1]:443",
		"https://[2001:db8::1]":    "[2001:db8::1]",
		"https://cluster.corp/x/y": "cluster.corp",
	} {
		got, err := hostFromVIP(in)
		if err != nil || got != want {
			t.Errorf("hostFromVIP(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}
