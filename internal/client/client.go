package client

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	v1client "github.com/cohesity/go-sdk/v1/client"
	v2client "github.com/cohesity/go-sdk/v2/client"
	httptransport "github.com/go-openapi/runtime/client"
	"github.com/go-openapi/strfmt"
	"github.com/hashicorp/go-cleanhttp"
)

const maxGetAttempts = 3

// retryDelay is the wait before retry number attempt (1, 2, ...): 1s, 2s, ...
var retryDelay = func(attempt int) time.Duration { return time.Second << (attempt - 1) }

// Client is an authenticated connection to a Cohesity cluster, shared by all resources.
//
// Every request made through V1 or V2 carries a cached bearer token. The token is
// obtained on the first request (not at construction, because the cluster may not
// exist yet when the provider is configured) and renewed once if the cluster
// answers 401. Pass a context to each operation with params.WithContext(ctx).
type Client struct {
	V1 *v1client.CohesityRESTAPI
	V2 *v2client.CohesityRESTAPI

	config Config
}

// New builds a Client from the resolved provider configuration. It does not contact the cluster.
func New(cfg Config) (*Client, error) {
	host, err := hostFromVIP(cfg.ClusterVIP)
	if err != nil {
		return nil, err
	}
	tlsCfg, err := tlsConfig(cfg)
	if err != nil {
		return nil, err
	}

	base := cleanhttp.DefaultPooledTransport()
	base.TLSClientConfig = tlsCfg
	logged := &loggingTransport{base: base}

	tokens := &tokenSource{
		login: newLogin(&http.Client{Transport: logged}, host, cfg),
	}
	httpClient := &http.Client{
		Transport: &retryTransport{
			base:     &authTransport{base: logged, tokens: tokens},
			attempts: maxGetAttempts,
			delay:    func(attempt int) time.Duration { return retryDelay(attempt) },
		},
	}

	return &Client{
		V1:     v1client.New(httptransport.NewWithClient(host, v1client.DefaultBasePath, v1client.DefaultSchemes, httpClient), strfmt.Default),
		V2:     v2client.New(httptransport.NewWithClient(host, v2client.DefaultBasePath, v2client.DefaultSchemes, httpClient), strfmt.Default),
		config: cfg,
	}, nil
}

// Config returns the provider configuration the client was built from.
func (c *Client) Config() Config {
	return c.config
}

// hostFromVIP accepts "host", "host:port" or "https://host[:port]" and returns "host[:port]".
func hostFromVIP(vip string) (string, error) {
	vip = strings.TrimSpace(vip)
	raw := vip
	if !strings.Contains(raw, "://") {
		raw = "//" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid cluster_vip %q: %w", vip, err)
	}
	if u.Scheme != "" && u.Scheme != "https" {
		return "", fmt.Errorf("invalid cluster_vip %q: only https is supported", vip)
	}
	if u.Hostname() == "" {
		return "", fmt.Errorf("invalid cluster_vip %q: no host", vip)
	}
	return u.Host, nil
}

func tlsConfig(cfg Config) (*tls.Config, error) {
	tc := &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: cfg.InsecureSkipVerify, // #nosec G402 -- explicit opt-in via insecure_skip_verify
	}
	if cfg.CACertificate != "" {
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM([]byte(cfg.CACertificate)) {
			return nil, errors.New("ca_certificate does not contain a valid PEM-encoded certificate")
		}
		tc.RootCAs = pool
	}
	return tc, nil
}
