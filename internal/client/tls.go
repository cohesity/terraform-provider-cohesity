package client

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// ParseCACertificates returns the certificates in a PEM bundle. Any block that is not a
// valid certificate (for example a private key pasted by mistake) is an error.
func ParseCACertificates(data string) ([]*x509.Certificate, error) {
	var certs []*x509.Certificate
	rest := []byte(data)
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			return nil, fmt.Errorf("PEM block %d is a %q, not a CERTIFICATE", len(certs)+1, block.Type)
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("PEM block %d is not a valid certificate: %w", len(certs)+1, err)
		}
		certs = append(certs, c)
	}
	if len(certs) == 0 {
		return nil, errors.New("no PEM-encoded certificate found")
	}
	return certs, nil
}

func tlsConfig(cfg Config) (*tls.Config, error) {
	tc := &tls.Config{
		MinVersion:         tls.VersionTLS12,
		ServerName:         cfg.TLSServerName,
		InsecureSkipVerify: cfg.InsecureSkipVerify, // #nosec G402 -- explicit opt-in via insecure_skip_verify
	}
	if cfg.CACertificate != "" {
		certs, err := ParseCACertificates(cfg.CACertificate)
		if err != nil {
			return nil, fmt.Errorf("invalid ca_certificate: %w", err)
		}
		// Only the supplied CAs are trusted, not the system roots.
		pool := x509.NewCertPool()
		for _, c := range certs {
			pool.AddCert(c)
		}
		tc.RootCAs = pool
	}
	return tc, nil
}

// permanentError marks a failure that retrying the request cannot fix.
type permanentError struct{ error }

func (e permanentError) Unwrap() error { return e.error }

func isPermanent(err error) bool {
	var p permanentError
	return errors.As(err, &p)
}

// tlsErrorTransport turns certificate verification failures into errors that say how to fix them.
type tlsErrorTransport struct {
	base http.RoundTripper
}

func (t *tlsErrorTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		err = explainTLSError(err)
	}
	return resp, err
}

func explainTLSError(err error) error {
	var (
		hostErr    x509.HostnameError
		authErr    x509.UnknownAuthorityError
		invalidErr x509.CertificateInvalidError
		verifyErr  *tls.CertificateVerificationError
		msg        string
	)
	switch {
	case errors.As(err, &hostErr):
		c := hostErr.Certificate
		if sans := subjectAltNames(c); len(sans) == 0 {
			msg = fmt.Sprintf("the cluster's TLS certificate (subject %q) has no Subject Alternative Names, so it cannot be verified for %q. "+
				"Install a certificate on the cluster whose Subject Alternative Names include %q, or set insecure_skip_verify = true (not recommended)",
				c.Subject.String(), hostErr.Host, hostErr.Host)
		} else {
			msg = fmt.Sprintf("the cluster's TLS certificate is valid for %s, not %q. "+
				"Set cluster_vip to one of those names, or set tls_server_name to the name to verify",
				strings.Join(sans, ", "), hostErr.Host)
		}
	case errors.As(err, &authErr):
		issuer := "unknown"
		if authErr.Cert != nil {
			issuer = authErr.Cert.Issuer.String()
		}
		msg = fmt.Sprintf("the cluster's TLS certificate is signed by an untrusted authority (issuer %q). "+
			"Set ca_certificate to the PEM of the CA that issued it, or set insecure_skip_verify = true (not recommended)", issuer)
	case errors.As(err, &invalidErr) && invalidErr.Reason == x509.Expired:
		c := invalidErr.Cert
		msg = fmt.Sprintf("the cluster's TLS certificate is expired or not yet valid (valid from %s to %s). Renew the certificate on the cluster",
			c.NotBefore.UTC().Format(time.RFC3339), c.NotAfter.UTC().Format(time.RFC3339))
	case errors.As(err, &verifyErr):
		// The macOS verifier reports some untrusted chains this way rather than as UnknownAuthorityError.
		issuer := "unknown"
		if len(verifyErr.UnverifiedCertificates) > 0 {
			issuer = verifyErr.UnverifiedCertificates[0].Issuer.String()
		}
		msg = fmt.Sprintf("the cluster's TLS certificate (issuer %q) failed verification. If a private CA issued it, "+
			"set ca_certificate to the PEM of that CA, or set insecure_skip_verify = true (not recommended)", issuer)
	default:
		return err
	}
	return permanentError{fmt.Errorf("%s: %w", msg, err)}
}

func subjectAltNames(c *x509.Certificate) []string {
	var sans []string
	for _, n := range c.DNSNames {
		sans = append(sans, "DNS:"+n)
	}
	for _, ip := range c.IPAddresses {
		sans = append(sans, "IP:"+ip.String())
	}
	return sans
}
