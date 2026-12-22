package provider

import (
	"context"
	"os"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/cohesity/terraform-provider-cohesity/internal/client"
	"github.com/cohesity/terraform-provider-cohesity/internal/fwvalidators"
	"github.com/cohesity/terraform-provider-cohesity/internal/resources/configuresmtp"
	"github.com/cohesity/terraform-provider-cohesity/internal/resources/configuresnmp"
	"github.com/cohesity/terraform-provider-cohesity/internal/resources/syslogserver"
)

const (
	envClusterVIP        = "COHESITY_IP"
	envClusterUsername   = "COHESITY_USERNAME"
	envClusterPassword   = "COHESITY_PASSWORD" // #nosec G101 -- environment variable name, not a credential
	envCACertFile        = "COHESITY_CA_CERT_FILE"
	envTLSServerName     = "COHESITY_TLS_SERVER_NAME"
	envInsecure          = "COHESITY_INSECURE_SKIP_VERIFY"
	defaultClusterDomain = "LOCAL"
)

var _ provider.Provider = (*cohesityProvider)(nil)

type cohesityProvider struct {
	version string
}

type cohesityProviderModel struct {
	ClusterVIP         types.String `tfsdk:"cluster_vip"`
	ClusterUsername    types.String `tfsdk:"cluster_username"`
	ClusterPassword    types.String `tfsdk:"cluster_password"`
	SupportPassword    types.String `tfsdk:"support_password"`
	ClusterDomain      types.String `tfsdk:"cluster_domain"`
	CACertificate      types.String `tfsdk:"ca_certificate"`
	TLSServerName      types.String `tfsdk:"tls_server_name"`
	InsecureSkipVerify types.Bool   `tfsdk:"insecure_skip_verify"`
}

// New returns a constructor for the Cohesity provider.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &cohesityProvider{version: version}
	}
}

func (p *cohesityProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "cohesity"
	resp.Version = p.version
}

func (p *cohesityProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manage Cohesity clusters and their protection configuration.",
		Attributes: map[string]schema.Attribute{
			"cluster_vip": schema.StringAttribute{
				Optional:    true,
				Description: "IP or hostname of Cohesity cluster node. Can also be set with the " + envClusterVIP + " environment variable.",
			},
			"cluster_username": schema.StringAttribute{
				Optional:    true,
				Description: "Cohesity cluster username. Can also be set with the " + envClusterUsername + " environment variable.",
			},
			"cluster_password": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "Cohesity cluster password. Can also be set with the " + envClusterPassword + " environment variable.",
			},
			"support_password": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "support password for the Cohesity cluster",
			},
			"cluster_domain": schema.StringAttribute{
				Optional:    true,
				Description: "The domain name of cohesity user. Defaults to " + defaultClusterDomain + ".",
			},
			"ca_certificate": schema.StringAttribute{
				Optional: true,
				Description: "PEM-encoded CA certificate (or bundle) that issued the cluster's TLS certificate. When set, only these CAs " +
					"are trusted; otherwise the system trust store is used. The cluster's certificate must list the address in " +
					"cluster_vip (or tls_server_name) as a Subject Alternative Name. Can also be set with the " + envCACertFile +
					" environment variable, which holds the path to a PEM file.",
				Validators: []validator.String{fwvalidators.PEMCertificates()},
			},
			"tls_server_name": schema.StringAttribute{
				Optional: true,
				Description: "Name to verify the cluster's TLS certificate against, when it differs from cluster_vip; for example, " +
					"the cluster's FQDN when connecting by IP. Can also be set with the " + envTLSServerName + " environment variable.",
			},
			"insecure_skip_verify": schema.BoolAttribute{
				Optional: true,
				Description: "Skip verification of the cluster's TLS certificate. Not recommended; prefer ca_certificate. " +
					"Can also be set with the " + envInsecure + " environment variable.",
			},
		},
	}
}

func (p *cohesityProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var data cohesityProviderModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	for attr, v := range map[string]types.String{
		"cluster_vip":      data.ClusterVIP,
		"cluster_username": data.ClusterUsername,
		"cluster_password": data.ClusterPassword,
		"support_password": data.SupportPassword,
		"cluster_domain":   data.ClusterDomain,
		"ca_certificate":   data.CACertificate,
		"tls_server_name":  data.TLSServerName,
	} {
		if v.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root(attr), "Unknown provider configuration value",
				"The provider cannot be configured because "+attr+" is not known until apply. Set it to a static value or use an environment variable.")
		}
	}
	if data.InsecureSkipVerify.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("insecure_skip_verify"), "Unknown provider configuration value",
			"The provider cannot be configured because insecure_skip_verify is not known until apply.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	cfg := client.Config{
		ClusterVIP:      valueOrEnv(data.ClusterVIP, envClusterVIP),
		ClusterUsername: valueOrEnv(data.ClusterUsername, envClusterUsername),
		ClusterPassword: valueOrEnv(data.ClusterPassword, envClusterPassword),
		SupportPassword: data.SupportPassword.ValueString(),
		ClusterDomain:   valueOrDefault(data.ClusterDomain, defaultClusterDomain),
		TLSServerName:   valueOrEnv(data.TLSServerName, envTLSServerName),
	}
	var diags diag.Diagnostics
	cfg.CACertificate, diags = caCertificate(data.CACertificate)
	resp.Diagnostics.Append(diags...)
	cfg.InsecureSkipVerify, diags = insecureSkipVerify(data.InsecureSkipVerify)
	resp.Diagnostics.Append(diags...)

	for _, missing := range []struct {
		attr, env, value string
	}{
		{"cluster_vip", envClusterVIP, cfg.ClusterVIP},
		{"cluster_username", envClusterUsername, cfg.ClusterUsername},
		{"cluster_password", envClusterPassword, cfg.ClusterPassword},
	} {
		if missing.value == "" {
			resp.Diagnostics.AddAttributeError(path.Root(missing.attr), "Missing Cohesity provider configuration",
				"Set "+missing.attr+" in the provider configuration or the "+missing.env+" environment variable.")
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	if cfg.InsecureSkipVerify {
		resp.Diagnostics.AddAttributeWarning(path.Root("insecure_skip_verify"), "TLS certificate verification disabled",
			"insecure_skip_verify is true, so the cluster's TLS certificate is not verified and the connection, including "+
				"the cluster password, can be intercepted. Install a certificate on the cluster and set ca_certificate instead.")
		if cfg.CACertificate != "" || cfg.TLSServerName != "" {
			resp.Diagnostics.AddAttributeWarning(path.Root("insecure_skip_verify"), "TLS settings ignored",
				"ca_certificate and tls_server_name have no effect while insecure_skip_verify is true.")
		}
	}

	c, err := client.New(cfg)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Cohesity provider configuration", err.Error())
		return
	}

	tflog.Info(ctx, "Configured Cohesity provider", map[string]any{
		"cluster_vip":    cfg.ClusterVIP,
		"cluster_domain": cfg.ClusterDomain,
	})

	resp.ResourceData = c
	resp.DataSourceData = c
}

func (p *cohesityProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		configuresmtp.NewResource,
		configuresnmp.NewResource,
		syslogserver.NewResource,
	}
}

func (p *cohesityProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return nil
}

func valueOrEnv(v types.String, env string) string {
	if s := v.ValueString(); s != "" {
		return s
	}
	return os.Getenv(env)
}

// caCertificate returns ca_certificate, or the contents of the file named by COHESITY_CA_CERT_FILE.
func caCertificate(v types.String) (string, diag.Diagnostics) {
	var diags diag.Diagnostics
	if s := v.ValueString(); s != "" {
		return s, diags
	}
	file := os.Getenv(envCACertFile)
	if file == "" {
		return "", diags
	}
	b, err := os.ReadFile(file) // #nosec G304 G703 -- path chosen by the operator running Terraform
	if err != nil {
		diags.AddAttributeError(path.Root("ca_certificate"), "Unreadable CA certificate file",
			"Reading the file named by "+envCACertFile+": "+err.Error())
		return "", diags
	}
	if _, err := client.ParseCACertificates(string(b)); err != nil {
		diags.AddAttributeError(path.Root("ca_certificate"), "Invalid PEM certificate",
			"The file named by "+envCACertFile+" ("+file+"): "+err.Error())
	}
	return string(b), diags
}

// insecureSkipVerify returns insecure_skip_verify, or COHESITY_INSECURE_SKIP_VERIFY when it is not set.
func insecureSkipVerify(v types.Bool) (bool, diag.Diagnostics) {
	var diags diag.Diagnostics
	if !v.IsNull() {
		return v.ValueBool(), diags
	}
	env := os.Getenv(envInsecure)
	if env == "" {
		return false, diags
	}
	b, err := strconv.ParseBool(env)
	if err != nil {
		diags.AddAttributeError(path.Root("insecure_skip_verify"), "Invalid "+envInsecure,
			envInsecure+" must be true or false, got "+strconv.Quote(env)+".")
	}
	return b, diags
}

func valueOrDefault(v types.String, def string) string {
	if s := v.ValueString(); s != "" {
		return s
	}
	return def
}
