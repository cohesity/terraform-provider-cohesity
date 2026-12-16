package provider

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/cohesity/terraform-provider-cohesity/internal/client"
)

func protoV6Server(t *testing.T) tfprotov6.ProviderServer {
	t.Helper()
	srv, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatalf("creating provider server: %s", err)
	}
	return srv
}

func TestProvider_schemaIsValid(t *testing.T) {
	resp, err := protoV6Server(t).GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatalf("GetProviderSchema: %s", err)
	}
	for _, d := range resp.Diagnostics {
		t.Errorf("schema diagnostic: %s: %s", d.Summary, d.Detail)
	}
}

var credentialAttrPattern = regexp.MustCompile(`(?i)(^|_)(password|passwd|secret|token|private_key|api_key|apikey|access_key|credentials?|passphrase)($|_)`)

func checkSensitiveBlock(t *testing.T, path string, b *tfprotov6.SchemaBlock) {
	for _, a := range b.Attributes {
		checkSensitiveAttr(t, path, a)
	}
	for _, nb := range b.BlockTypes {
		checkSensitiveBlock(t, path+"."+nb.TypeName, nb.Block)
	}
}

func checkSensitiveAttr(t *testing.T, path string, a *tfprotov6.SchemaAttribute) {
	attrPath := path + "." + a.Name
	if credentialAttrPattern.MatchString(a.Name) && !a.Sensitive {
		t.Errorf("%s looks like a credential but is not marked Sensitive", attrPath)
	}
	if a.NestedType != nil {
		for _, na := range a.NestedType.Attributes {
			checkSensitiveAttr(t, attrPath, na)
		}
	}
}

func TestProvider_credentialAttributesSensitive(t *testing.T) {
	resp, err := protoV6Server(t).GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatalf("GetProviderSchema: %s", err)
	}
	checkSensitiveBlock(t, "provider", resp.Provider.Block)
	for name, s := range resp.ResourceSchemas {
		checkSensitiveBlock(t, name, s.Block)
	}
	for name, s := range resp.DataSourceSchemas {
		checkSensitiveBlock(t, "data."+name, s.Block)
	}
}

// configure runs Configure with the given attribute values; unset attributes are null.
func configure(t *testing.T, vals map[string]tftypes.Value) *provider.ConfigureResponse {
	t.Helper()
	ctx := context.Background()
	p := New("test")()

	schemaResp := &provider.SchemaResponse{}
	p.Schema(ctx, provider.SchemaRequest{}, schemaResp)
	objType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)

	attrs := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, typ := range objType.AttributeTypes {
		if v, ok := vals[name]; ok {
			attrs[name] = v
		} else {
			attrs[name] = tftypes.NewValue(typ, nil)
		}
	}

	resp := &provider.ConfigureResponse{}
	p.Configure(ctx, provider.ConfigureRequest{
		Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, attrs)},
	}, resp)
	return resp
}

func str(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }

func clearProviderEnv(t *testing.T) {
	for _, env := range []string{envClusterVIP, envClusterUsername, envClusterPassword, envCACertFile, envTLSServerName, envInsecure} {
		t.Setenv(env, "")
	}
}

func configured(t *testing.T, resp *provider.ConfigureResponse) *client.Config {
	t.Helper()
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected errors: %v", resp.Diagnostics.Errors())
	}
	c, ok := resp.ResourceData.(*client.Client)
	if !ok {
		t.Fatalf("ResourceData is %T, want *client.Client", resp.ResourceData)
	}
	if resp.DataSourceData != resp.ResourceData {
		t.Errorf("DataSourceData and ResourceData differ")
	}
	cfg := c.Config()
	return &cfg
}

func TestConfigure_fromConfig(t *testing.T) {
	clearProviderEnv(t)
	cfg := configured(t, configure(t, map[string]tftypes.Value{
		"cluster_vip":      str("10.0.0.1"),
		"cluster_username": str("admin"),
		"cluster_password": str("secret"),
		"cluster_domain":   str("CORP"),
	}))
	want := client.Config{ClusterVIP: "10.0.0.1", ClusterUsername: "admin", ClusterPassword: "secret", ClusterDomain: "CORP"}
	if *cfg != want {
		t.Errorf("got %+v, want %+v", *cfg, want)
	}
}

func TestConfigure_envFallbackAndDefaultDomain(t *testing.T) {
	clearProviderEnv(t)
	t.Setenv(envClusterVIP, "10.0.0.2")
	t.Setenv(envClusterUsername, "env-user")
	t.Setenv(envClusterPassword, "env-pass")
	cfg := configured(t, configure(t, nil))
	want := client.Config{ClusterVIP: "10.0.0.2", ClusterUsername: "env-user", ClusterPassword: "env-pass", ClusterDomain: defaultClusterDomain}
	if *cfg != want {
		t.Errorf("got %+v, want %+v", *cfg, want)
	}
}

func TestConfigure_configOverridesEnv(t *testing.T) {
	clearProviderEnv(t)
	t.Setenv(envClusterVIP, "10.0.0.2")
	t.Setenv(envClusterUsername, "env-user")
	t.Setenv(envClusterPassword, "env-pass")
	cfg := configured(t, configure(t, map[string]tftypes.Value{
		"cluster_username": str("cfg-user"),
	}))
	if cfg.ClusterUsername != "cfg-user" || cfg.ClusterVIP != "10.0.0.2" {
		t.Errorf("got %+v, want cluster_username from config and cluster_vip from env", *cfg)
	}
}

func TestConfigure_missingCredentials(t *testing.T) {
	clearProviderEnv(t)
	resp := configure(t, nil)
	if got := resp.Diagnostics.ErrorsCount(); got != 3 {
		t.Fatalf("got %d errors, want 3 (vip, username, password): %v", got, resp.Diagnostics.Errors())
	}
	if resp.ResourceData != nil {
		t.Errorf("ResourceData set despite errors")
	}
}

func TestConfigure_unknownValue(t *testing.T) {
	clearProviderEnv(t)
	resp := configure(t, map[string]tftypes.Value{
		"cluster_vip":      tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"cluster_username": str("admin"),
		"cluster_password": str("secret"),
	})
	if !hasAttributeError(resp.Diagnostics, "Unknown provider configuration value") {
		t.Fatalf("want unknown-value error, got %v", resp.Diagnostics)
	}
}

func TestConfigure_insecureSkipVerifyWarns(t *testing.T) {
	clearProviderEnv(t)
	resp := configure(t, map[string]tftypes.Value{
		"cluster_vip":          str("10.0.0.1"),
		"cluster_username":     str("admin"),
		"cluster_password":     str("secret"),
		"insecure_skip_verify": tftypes.NewValue(tftypes.Bool, true),
	})
	cfg := configured(t, resp)
	if !cfg.InsecureSkipVerify {
		t.Errorf("InsecureSkipVerify not propagated")
	}
	if resp.Diagnostics.WarningsCount() != 1 {
		t.Errorf("got %d warnings, want 1", resp.Diagnostics.WarningsCount())
	}
}

func TestConfigure_invalidCACertificate(t *testing.T) {
	clearProviderEnv(t)
	resp := configure(t, map[string]tftypes.Value{
		"cluster_vip":      str("10.0.0.1"),
		"cluster_username": str("admin"),
		"cluster_password": str("secret"),
		"ca_certificate":   str("not a certificate"),
	})
	if !hasAttributeError(resp.Diagnostics, "Invalid Cohesity provider configuration") {
		t.Fatalf("want invalid configuration error, got %v", resp.Diagnostics)
	}
	if resp.ResourceData != nil {
		t.Errorf("ResourceData set despite errors")
	}
}

var credentials = map[string]tftypes.Value{
	"cluster_vip":      str("10.0.0.1"),
	"cluster_username": str("admin"),
	"cluster_password": str("secret"),
}

func withCredentials(extra map[string]tftypes.Value) map[string]tftypes.Value {
	vals := maps.Clone(credentials)
	maps.Copy(vals, extra)
	return vals
}

func testCAPEM(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "CA"},
		NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestConfigure_tlsSettingsFromEnv(t *testing.T) {
	clearProviderEnv(t)
	caPEM := testCAPEM(t)
	file := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(file, []byte(caPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(envCACertFile, file)
	t.Setenv(envTLSServerName, "cluster.example.com")

	cfg := configured(t, configure(t, withCredentials(nil)))
	if cfg.CACertificate != caPEM || cfg.TLSServerName != "cluster.example.com" || cfg.InsecureSkipVerify {
		t.Errorf("got %+v, want CA from %s, server name from env, verification on", *cfg, envCACertFile)
	}
}

func TestConfigure_tlsSettingsConfigOverridesEnv(t *testing.T) {
	clearProviderEnv(t)
	t.Setenv(envCACertFile, filepath.Join(t.TempDir(), "missing.pem"))
	t.Setenv(envTLSServerName, "env.example.com")
	t.Setenv(envInsecure, "true")
	caPEM := testCAPEM(t)

	cfg := configured(t, configure(t, withCredentials(map[string]tftypes.Value{
		"ca_certificate":       str(caPEM),
		"tls_server_name":      str("cfg.example.com"),
		"insecure_skip_verify": tftypes.NewValue(tftypes.Bool, false),
	})))
	if cfg.CACertificate != caPEM || cfg.TLSServerName != "cfg.example.com" || cfg.InsecureSkipVerify {
		t.Errorf("got %+v, want every TLS setting from config", *cfg)
	}
}

func TestConfigure_insecureSkipVerifyFromEnv(t *testing.T) {
	for env, want := range map[string]bool{"true": true, "1": true, "false": false} {
		t.Run(env, func(t *testing.T) {
			clearProviderEnv(t)
			t.Setenv(envInsecure, env)
			if got := configured(t, configure(t, withCredentials(nil))).InsecureSkipVerify; got != want {
				t.Errorf("InsecureSkipVerify = %v, want %v", got, want)
			}
		})
	}
}

func TestConfigure_invalidTLSEnv(t *testing.T) {
	notPEM := filepath.Join(t.TempDir(), "key.pem")
	if err := os.WriteFile(notPEM, []byte("-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct{ env, value, summary string }{
		"insecure not a bool": {envInsecure, "yes please", "Invalid " + envInsecure},
		"CA file missing":     {envCACertFile, filepath.Join(t.TempDir(), "missing.pem"), "Unreadable CA certificate file"},
		"CA file not a cert":  {envCACertFile, notPEM, "Invalid PEM certificate"},
	} {
		t.Run(name, func(t *testing.T) {
			clearProviderEnv(t)
			t.Setenv(tc.env, tc.value)
			resp := configure(t, withCredentials(nil))
			if !hasAttributeError(resp.Diagnostics, tc.summary) {
				t.Fatalf("want %q, got %v", tc.summary, resp.Diagnostics)
			}
			if resp.ResourceData != nil {
				t.Errorf("ResourceData set despite errors")
			}
		})
	}
}

func TestConfigure_insecureWithTLSSettingsWarns(t *testing.T) {
	clearProviderEnv(t)
	resp := configure(t, withCredentials(map[string]tftypes.Value{
		"ca_certificate":       str(testCAPEM(t)),
		"insecure_skip_verify": tftypes.NewValue(tftypes.Bool, true),
	}))
	configured(t, resp)
	if got := resp.Diagnostics.WarningsCount(); got != 2 {
		t.Errorf("got %d warnings, want 2 (verification disabled, ca_certificate ignored): %v", got, resp.Diagnostics)
	}
}

func TestValidateConfig_rejectsInvalidCACertificate(t *testing.T) {
	srv := protoV6Server(t)
	schemaResp, err := srv.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	objType := schemaResp.Provider.ValueType().(tftypes.Object)
	attrs := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		attrs[name] = tftypes.NewValue(typ, nil)
	}
	attrs["ca_certificate"] = str("not a certificate")
	cfg, err := tfprotov6.NewDynamicValue(objType, tftypes.NewValue(objType, attrs))
	if err != nil {
		t.Fatal(err)
	}

	resp, err := srv.ValidateProviderConfig(context.Background(), &tfprotov6.ValidateProviderConfigRequest{Config: &cfg})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError && d.Summary == "Invalid PEM certificate" {
			return
		}
	}
	t.Fatalf("terraform validate must reject an invalid ca_certificate, got %+v", resp.Diagnostics)
}

func hasAttributeError(diags diag.Diagnostics, summary string) bool {
	for _, d := range diags.Errors() {
		if d.Summary() == summary {
			return true
		}
	}
	return false
}
