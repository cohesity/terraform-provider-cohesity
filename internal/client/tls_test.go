package client

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

func newTestCA(t *testing.T) *testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	return &testCA{cert: cert, key: key}
}

func (ca *testCA) pem() string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.cert.Raw}))
}

// issue returns a server certificate signed by ca; edit adjusts the template before signing.
func (ca *testCA) issue(t *testing.T, edit func(*x509.Certificate)) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "Cohesity Inc Server"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	edit(tmpl)
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// tlsCluster serves cert and counts connections, to prove failed handshakes are not retried.
func tlsCluster(t *testing.T, cert tls.Certificate) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var conns atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == loginPath {
			jsonOK(w, http.StatusCreated, `{"accessToken":"tok"}`)
			return
		}
		jsonOK(w, http.StatusOK, `{}`)
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			conns.Add(1)
		}
	}
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv, &conns
}

func tlsClusterConfig(srv *httptest.Server, caPEM string) Config {
	return Config{
		ClusterVIP:      strings.TrimPrefix(srv.URL, "https://"),
		ClusterUsername: "admin",
		ClusterPassword: "s3cret",
		ClusterDomain:   "LOCAL",
		CACertificate:   caPEM,
	}
}

func TestClient_TLSErrorsExplainTheFix(t *testing.T) {
	ca := newTestCA(t)
	localhost := net.IPv4(127, 0, 0, 1)

	for name, tc := range map[string]struct {
		edit       func(*x509.Certificate)
		trustCA    bool
		serverName string
		want       []string // substrings of the error; nil means success
	}{
		"certificate without SANs (Cohesity factory certificate)": {
			edit:    func(*x509.Certificate) {},
			trustCA: true,
			want:    []string{"has no Subject Alternative Names", `include "127.0.0.1"`, "insecure_skip_verify"},
		},
		"SAN for another name": {
			edit:    func(c *x509.Certificate) { c.DNSNames = []string{"cluster.example.com"} },
			trustCA: true,
			want:    []string{"valid for DNS:cluster.example.com, not \"127.0.0.1\"", "tls_server_name"},
		},
		"tls_server_name matches the SAN": {
			edit:       func(c *x509.Certificate) { c.DNSNames = []string{"cluster.example.com"} },
			trustCA:    true,
			serverName: "cluster.example.com",
		},
		"untrusted CA": {
			edit: func(c *x509.Certificate) { c.IPAddresses = []net.IP{localhost} },
			want: []string{`issuer "CN=Test CA"`, "ca_certificate to the PEM"},
		},
		"expired": {
			edit: func(c *x509.Certificate) {
				c.IPAddresses = []net.IP{localhost}
				c.NotAfter = time.Now().Add(-time.Minute)
			},
			trustCA: true,
			want:    []string{"expired or not yet valid", "Renew"},
		},
		"valid IP SAN": {
			edit:    func(c *x509.Certificate) { c.IPAddresses = []net.IP{localhost} },
			trustCA: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv, conns := tlsCluster(t, ca.issue(t, tc.edit))
			cfg := tlsClusterConfig(srv, "")
			if tc.trustCA {
				cfg.CACertificate = ca.pem()
			}
			cfg.TLSServerName = tc.serverName

			err := getCluster(newTestClient(t, cfg))
			if tc.want == nil {
				if err != nil {
					t.Fatalf("GetCluster: %s", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected an error")
			}
			for _, s := range tc.want {
				if !strings.Contains(err.Error(), s) {
					t.Errorf("error does not contain %q:\n%s", s, err)
				}
			}
			if !isPermanent(err) {
				t.Errorf("certificate error not marked permanent: %s", err)
			}
			if got := conns.Load(); got != 1 {
				t.Errorf("connections = %d, want 1 (certificate errors must not be retried)", got)
			}
		})
	}
}

func TestClient_caCertificateReplacesSystemRoots(t *testing.T) {
	trusted, other := newTestCA(t), newTestCA(t)
	srv, _ := tlsCluster(t, other.issue(t, func(c *x509.Certificate) { c.IPAddresses = []net.IP{net.IPv4(127, 0, 0, 1)} }))
	err := getCluster(newTestClient(t, tlsClusterConfig(srv, trusted.pem())))
	if err == nil || !strings.Contains(err.Error(), "untrusted authority") {
		t.Fatalf("certificate from a CA other than ca_certificate must be rejected, got %v", err)
	}
}
