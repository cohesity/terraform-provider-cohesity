// Package configuresnmp implements cohesity_configure_snmp, the cluster's SNMP setting.
package configuresnmp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cohesity/go-sdk/v2/client/snmp_config"
	"github.com/cohesity/go-sdk/v2/models"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/cohesity/terraform-provider-cohesity/internal/client"
)

var (
	_ resource.Resource                   = (*configureSNMPResource)(nil)
	_ resource.ResourceWithConfigure      = (*configureSNMPResource)(nil)
	_ resource.ResourceWithImportState    = (*configureSNMPResource)(nil)
	_ resource.ResourceWithValidateConfig = (*configureSNMPResource)(nil)
)

// NewResource returns the cohesity_configure_snmp resource.
func NewResource() resource.Resource {
	return &configureSNMPResource{}
}

type configureSNMPResource struct {
	client *client.Client
}

func (r *configureSNMPResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + ResourceCohesityConfigureSNMP
}

func (r *configureSNMPResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	port := []validator.Int64{int64validator.Between(1, 65535)}
	resp.Schema = schema.Schema{
		Description: ConfigureSNMPDescResource,
		Attributes: map[string]schema.Attribute{
			ConfigureSNMPFieldID: schema.StringAttribute{
				Computed:      true,
				Description:   ConfigureSNMPDescID,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			ConfigureSNMPFieldServer: schema.StringAttribute{
				Required:    true,
				Description: ConfigureSNMPDescServer,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			ConfigureSNMPFieldAgentPort: schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(161),
				Description: ConfigureSNMPDescAgentPort,
				Validators:  port,
			},
			ConfigureSNMPFieldTrapPort: schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(162),
				Description: ConfigureSNMPDescTrapPort,
				Validators:  port,
			},
			ConfigureSNMPFieldSnmpVersion: schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(SnmpVersionV2C),
				Description: ConfigureSNMPDescSnmpVersion,
				Validators:  []validator.String{stringvalidator.OneOf(SnmpVersionV2C, SnmpVersionV3)},
			},
		},
		Blocks: map[string]schema.Block{
			ConfigureSNMPFieldReadUser:  userBlock(ConfigureSNMPDescReadUser),
			ConfigureSNMPFieldWriteUser: userBlock(ConfigureSNMPDescWriteUser),
			ConfigureSNMPFieldTrapUser:  userBlock(ConfigureSNMPDescTrapUser),
		},
	}
}

func userBlock(description string) schema.ListNestedBlock {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	return schema.ListNestedBlock{
		Description: description + ConfigureSNMPDescUserBlockSuffix,
		Validators:  []validator.List{listvalidator.SizeAtMost(1)},
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				ConfigureSNMPFieldUserName: schema.StringAttribute{
					Optional:    true,
					Computed:    true,
					Description: ConfigureSNMPDescUserName,
					Validators:  nonEmpty,
				},
				ConfigureSNMPFieldAuthProtocol: schema.StringAttribute{
					Optional:    true,
					Description: ConfigureSNMPDescAuthProtocol,
					Validators:  []validator.String{stringvalidator.OneOf(AuthProtocols...)},
				},
				ConfigureSNMPFieldAuthPassword: schema.StringAttribute{
					Optional:    true,
					Sensitive:   true,
					Description: ConfigureSNMPDescAuthPassword,
					Validators:  nonEmpty,
				},
				ConfigureSNMPFieldPrivProtocol: schema.StringAttribute{
					Optional:    true,
					Description: ConfigureSNMPDescPrivProtocol,
					Validators:  []validator.String{stringvalidator.OneOf(PrivProtocols...)},
				},
				ConfigureSNMPFieldPrivPassword: schema.StringAttribute{
					Optional:    true,
					Sensitive:   true,
					Description: ConfigureSNMPDescPrivPassword,
					Validators:  nonEmpty,
				},
			},
		},
	}
}

func (r *configureSNMPResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T.", req.ProviderData))
		return
	}
	r.client = c
}

// ValidateConfig warns about configurations the cluster rejects or partly ignores. Blocks
// may be unknown here (dynamic blocks), so they are read one at a time and skipped then.
func (r *configureSNMPResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var version types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(ConfigureSNMPFieldSnmpVersion), &version)...)
	if resp.Diagnostics.HasError() || version.IsUnknown() {
		return
	}
	v := version.ValueString()
	if v == "" {
		v = SnmpVersionV2C
	}

	hasReadOrWrite, allKnown := false, true
	for _, block := range []string{ConfigureSNMPFieldReadUser, ConfigureSNMPFieldWriteUser, ConfigureSNMPFieldTrapUser} {
		users, known, diags := configUsers(ctx, req.Config, block)
		resp.Diagnostics.Append(diags...)
		if !known {
			allKnown = false
			continue
		}
		if block != ConfigureSNMPFieldTrapUser && len(users) > 0 {
			hasReadOrWrite = true
		}
		for i, u := range users {
			p := path.Root(block).AtListIndex(i)
			switch {
			case v == SnmpVersionV2C && u.hasSecuritySettings():
				resp.Diagnostics.AddAttributeWarning(p, ConfigureSNMPWarnV2CSecurity, ConfigureSNMPWarnV2CSecurityDetail)
			case v == SnmpVersionV3 && !u.PrivProtocol.IsNull() && u.AuthProtocol.IsNull():
				resp.Diagnostics.AddAttributeWarning(p.AtName(ConfigureSNMPFieldPrivProtocol),
					ConfigureSNMPWarnPrivWithoutAuth, ConfigureSNMPWarnPrivWithoutAuthDetail)
			}
		}
	}
	if allKnown && !hasReadOrWrite {
		resp.Diagnostics.AddAttributeWarning(path.Root(ConfigureSNMPFieldReadUser),
			ConfigureSNMPWarnNoReadWriteUser, ConfigureSNMPWarnNoReadWriteUserDetail)
	}
}

// configUsers reads one user block from configuration; known is false while it is unknown.
func configUsers(ctx context.Context, cfg tfsdk.Config, block string) (users []ConfigureSNMPUser, known bool, diags diag.Diagnostics) {
	var list types.List
	diags.Append(cfg.GetAttribute(ctx, path.Root(block), &list)...)
	if diags.HasError() || list.IsUnknown() {
		return nil, false, diags
	}
	diags.Append(list.ElementsAs(ctx, &users, true)...)
	return users, !diags.HasError(), diags
}

func (r *configureSNMPResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ConfigureSNMPModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg, err := r.put(ctx, plan, operationEnable)
	if err != nil {
		resp.Diagnostics.AddError(ConfigureSNMPErrCreate, err.Error())
		return
	}
	plan.ID = types.StringValue(fmt.Sprintf("snmp-config-%d", time.Now().Unix()))
	plan.fromAPI(cfg)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *configureSNMPResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ConfigureSNMPModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.client.V2.SnmpConfig.GetSnmpConfig(snmp_config.NewGetSnmpConfigParamsWithContext(ctx), nil)
	if err != nil {
		resp.Diagnostics.AddError(ConfigureSNMPErrRead, err.Error())
		return
	}
	if !enabled(got.Payload) {
		resp.State.RemoveResource(ctx)
		return
	}
	state.fromAPI(got.Payload)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *configureSNMPResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ConfigureSNMPModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg, err := r.put(ctx, plan, operationEnable)
	if err != nil {
		resp.Diagnostics.AddError(ConfigureSNMPErrUpdate, err.Error())
		return
	}
	plan.ID = state.ID
	plan.fromAPI(cfg)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *configureSNMPResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ConfigureSNMPModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.put(ctx, state, operationDisable); err != nil {
		resp.Diagnostics.AddError(ConfigureSNMPErrDelete, err.Error()+"\n\n"+ConfigureSNMPHintDelete)
	}
}

func (r *configureSNMPResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root(ConfigureSNMPFieldID), req, resp)
}

// put replaces the cluster's SNMP configuration with m and the given operation.
func (r *configureSNMPResource) put(ctx context.Context, m ConfigureSNMPModel, operation string) (*models.SnmpConfig, error) {
	resp, err := r.client.V2.SnmpConfig.UpdateSnmpConfig(
		snmp_config.NewUpdateSnmpConfigParamsWithContext(ctx).WithBody(m.toAPI(operation)), nil)
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

// enabled reports whether the cluster has an enabled SNMP configuration. The cluster
// answers "null" before SNMP is first configured, which go-sdk decodes as an empty struct.
func enabled(c *models.SnmpConfig) bool {
	return c != nil && c.Server != nil && *c.Server != "" &&
		(c.Operation == nil || *c.Operation != operationDisable)
}

func (m ConfigureSNMPModel) version() string {
	if v := m.SnmpVersion.ValueString(); v != "" {
		return v
	}
	return SnmpVersionV2C
}

func (m ConfigureSNMPModel) toAPI(operation string) *models.SnmpConfig {
	version := m.version()
	agentPort := int32(m.AgentPort.ValueInt64()) // #nosec G115 -- schema validates 1-65535
	trapPort := int32(m.TrapPort.ValueInt64())   // #nosec G115 -- schema validates 1-65535
	v := apiVersion[version]
	body := &models.SnmpConfig{
		Server:    m.Server.ValueStringPointer(),
		AgentPort: &agentPort,
		TrapPort:  &trapPort,
		Version:   &v,
		Operation: &operation,
		ReadUser:  firstUserToAPI(m.ReadUser, version),
		WriteUser: firstUserToAPI(m.WriteUser, version),
	}
	// Like earlier releases, a trap user is always sent.
	if len(m.TrapUser) > 0 {
		body.TrapUser = m.TrapUser[0].toAPI(version)
	} else {
		body.TrapUser = ConfigureSNMPUser{}.toAPI(version)
	}
	return body
}

func firstUserToAPI(users []ConfigureSNMPUser, version string) *models.SnmpUser {
	if len(users) == 0 {
		return nil
	}
	return users[0].toAPI(version)
}

func (u ConfigureSNMPUser) toAPI(version string) *models.SnmpUser {
	name := u.UserName.ValueString()
	if name == "" {
		name = defaultUser[version]
	}
	user := &models.SnmpUser{UserName: &name}
	if version == SnmpVersionV2C {
		// The values earlier releases sent for V2C; the cluster does not return them.
		user.AuthProtocol = strPtr("kAuthMD5")
		user.PrivProtocol = strPtr("kPrivDES")
		user.SecurityLevel = strPtr("kAuthPriv")
		return user
	}
	auth, priv := u.effectiveV3()
	switch {
	case auth == "":
		user.SecurityLevel = strPtr("kNoAuthNoPriv")
	case priv == "":
		user.SecurityLevel = strPtr("kAuthNoPriv")
	default:
		user.SecurityLevel = strPtr("kAuthPriv")
	}
	if auth != "" {
		user.AuthProtocol = strPtr("kAuth" + auth)
		user.AuthPassword = u.AuthPassword.ValueStringPointer()
	}
	if priv != "" {
		user.PrivProtocol = strPtr("kPriv" + priv)
		user.PrivPassword = u.PrivPassword.ValueStringPointer()
	}
	return user
}

// effectiveV3 returns the V3 protocols actually sent: privacy requires authentication.
func (u ConfigureSNMPUser) effectiveV3() (auth, priv string) {
	auth = u.AuthProtocol.ValueString()
	if auth == "" {
		return "", ""
	}
	return auth, u.PrivProtocol.ValueString()
}

func (u ConfigureSNMPUser) hasSecuritySettings() bool {
	return !u.AuthProtocol.IsNull() || !u.AuthPassword.IsNull() || !u.PrivProtocol.IsNull() || !u.PrivPassword.IsNull()
}

// fromAPI copies the attributes the cluster returns into m. Only user blocks already in
// m are updated, except after import, when m has no server yet and every user is taken.
func (m *ConfigureSNMPModel) fromAPI(c *models.SnmpConfig) {
	imported := m.Server.IsNull()
	m.Server = types.StringPointerValue(c.Server)
	if c.AgentPort != nil {
		m.AgentPort = types.Int64Value(int64(*c.AgentPort))
	}
	if c.TrapPort != nil {
		m.TrapPort = types.Int64Value(int64(*c.TrapPort))
	}
	if c.Version != nil && *c.Version == apiVersion[SnmpVersionV3] {
		m.SnmpVersion = types.StringValue(SnmpVersionV3)
	} else {
		m.SnmpVersion = types.StringValue(SnmpVersionV2C)
	}
	version := m.version()
	m.ReadUser = mergeUsers(m.ReadUser, c.ReadUser, version, imported)
	m.WriteUser = mergeUsers(m.WriteUser, c.WriteUser, version, imported)
	m.TrapUser = mergeUsers(m.TrapUser, c.TrapUser, version, imported)
}

func mergeUsers(prior []ConfigureSNMPUser, api *models.SnmpUser, version string, imported bool) []ConfigureSNMPUser {
	switch {
	case api == nil || api.UserName == nil:
		return nil
	case len(prior) > 0:
		return []ConfigureSNMPUser{mergeUser(&prior[0], api, version)}
	case imported:
		return []ConfigureSNMPUser{mergeUser(nil, api, version)}
	default:
		return nil
	}
}

// mergeUser takes the user name from the cluster and keeps passwords, which the cluster
// never returns. For V3, protocols follow the cluster when they differ from what was sent;
// V2C protocols are not stored by the cluster, so the configured values are kept.
func mergeUser(prior *ConfigureSNMPUser, api *models.SnmpUser, version string) ConfigureSNMPUser {
	u := ConfigureSNMPUser{
		AuthProtocol: types.StringNull(),
		AuthPassword: types.StringNull(),
		PrivProtocol: types.StringNull(),
		PrivPassword: types.StringNull(),
	}
	if prior != nil {
		// v2.1.4 state holds "" for values the cluster does not return.
		u = ConfigureSNMPUser{
			AuthProtocol: nullIfEmpty(prior.AuthProtocol.ValueString()),
			AuthPassword: nullIfEmpty(prior.AuthPassword.ValueString()),
			PrivProtocol: nullIfEmpty(prior.PrivProtocol.ValueString()),
			PrivPassword: nullIfEmpty(prior.PrivPassword.ValueString()),
		}
	}
	u.UserName = types.StringPointerValue(api.UserName)
	if version != SnmpVersionV3 {
		return u
	}
	var sentAuth, sentPriv string
	if prior != nil {
		sentAuth, sentPriv = prior.effectiveV3()
	}
	gotAuth := strings.TrimPrefix(deref(api.AuthProtocol), "kAuth")
	gotPriv := strings.TrimPrefix(deref(api.PrivProtocol), "kPriv")
	if gotAuth != sentAuth || gotPriv != sentPriv {
		u.AuthProtocol = nullIfEmpty(gotAuth)
		u.PrivProtocol = nullIfEmpty(gotPriv)
	}
	return u
}

func strPtr(s string) *string { return &s }

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func nullIfEmpty(s string) types.String {
	if s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}
