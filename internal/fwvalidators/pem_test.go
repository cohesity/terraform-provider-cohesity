package fwvalidators

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func testCertPEM(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "test CA"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IsCA:         true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestPEMCertificates(t *testing.T) {
	cert := testCertPEM(t)
	key := "-----BEGIN PRIVATE KEY-----\nc2VjcmV0\n-----END PRIVATE KEY-----\n"
	for name, tc := range map[string]struct {
		value   types.String
		wantErr bool
	}{
		"one certificate":      {types.StringValue(cert), false},
		"bundle":               {types.StringValue(cert + cert), false},
		"null":                 {types.StringNull(), false},
		"unknown":              {types.StringUnknown(), false},
		"empty":                {types.StringValue(""), true},
		"not PEM":              {types.StringValue("not a certificate"), true},
		"private key":          {types.StringValue(key), true},
		"certificate then key": {types.StringValue(cert + key), true},
		"corrupt certificate":  {types.StringValue("-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"), true},
	} {
		t.Run(name, func(t *testing.T) {
			resp := &validator.StringResponse{}
			PEMCertificates().ValidateString(context.Background(), validator.StringRequest{Path: path.Root("ca_certificate"), ConfigValue: tc.value}, resp)
			if got := resp.Diagnostics.HasError(); got != tc.wantErr {
				t.Fatalf("error = %v, want %v: %v", got, tc.wantErr, resp.Diagnostics)
			}
			for _, d := range resp.Diagnostics {
				if strings.Contains(d.Detail(), "c2VjcmV0") {
					t.Errorf("diagnostic echoes the value: %s", d.Detail())
				}
			}
		})
	}
}
