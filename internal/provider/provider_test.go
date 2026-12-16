package provider

import (
	"context"
	"regexp"
	"testing"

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
	for _, env := range []string{envClusterVIP, envClusterUsername, envClusterPassword} {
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

func hasAttributeError(diags diag.Diagnostics, summary string) bool {
	for _, d := range diags.Errors() {
		if d.Summary() == summary {
			return true
		}
	}
	return false
}
