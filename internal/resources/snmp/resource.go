// Package snmp implements cohesity_configure_snmp, the cluster's SNMP setting.
package snmp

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
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/cohesity/terraform-provider-cohesity/internal/client"
)

var (
	_ resource.Resource                   = (*snmpResource)(nil)
	_ resource.ResourceWithConfigure      = (*snmpResource)(nil)
	_ resource.ResourceWithImportState    = (*snmpResource)(nil)
	_ resource.ResourceWithValidateConfig = (*snmpResource)(nil)
)

const (
	versionV2C = "V2C"
	versionV3  = "V3"

	operationEnable  = "kOperationEnable"
	operationDisable = "kOperationDisable"
)

var (
	authProtocols = []string{"MD5", "SHA", "SHA224", "SHA256", "SHA384", "SHA512"}
	privProtocols = []string{"DES", "AES", "AES192", "AES256"}

	apiVersion     = map[string]string{versionV2C: "kSnmpV2", versionV3: "kSnmpV3"}
	defaultUser    = map[string]string{versionV2C: "cohesityV2Public", versionV3: "cohesityV3Public"}
	userBlockNames = []string{"read_user", "write_user", "trap_user"}
)

// NewResource returns the cohesity_configure_snmp resource.
func NewResource() resource.Resource {
	return &snmpResource{}
}

type snmpResource struct {
	client *client.Client
}

type snmpModel struct {
	ID          types.String `tfsdk:"id"`
	Server      types.String `tfsdk:"server"`
	AgentPort   types.Int64  `tfsdk:"agent_port"`
	TrapPort    types.Int64  `tfsdk:"trap_port"`
	SnmpVersion types.String `tfsdk:"snmp_version"`
	ReadUser    []userModel  `tfsdk:"read_user"`
	WriteUser   []userModel  `tfsdk:"write_user"`
	TrapUser    []userModel  `tfsdk:"trap_user"`
}

type userModel struct {
	UserName     types.String `tfsdk:"user_name"`
	AuthProtocol types.String `tfsdk:"auth_protocol"`
	AuthPassword types.String `tfsdk:"auth_password"`
	PrivProtocol types.String `tfsdk:"priv_protocol"`
	PrivPassword types.String `tfsdk:"priv_password"`
}

func (r *snmpResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_configure_snmp"
}

func (r *snmpResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	port := []validator.Int64{int64validator.Between(1, 65535)}
	resp.Schema = schema.Schema{
		Description: "Configures SNMP on the Cohesity cluster. The cluster has a single SNMP configuration: creating this " +
			"resource replaces any existing one. The cluster cannot delete it, so destroying this resource disables SNMP. " +
			"The cluster checks that server is reachable on every change, including when SNMP is disabled, and " +
			"requires a read_user or write_user.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Identifier of this configuration in Terraform state.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"server": schema.StringAttribute{
				Required:    true,
				Description: "Server is the IP address of Network Management System. It must be reachable from the cluster.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"agent_port": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(161),
				Description: "AgentPort is the port the cluster's SNMP agent listens on. Defaults to 161.",
				Validators:  port,
			},
			"trap_port": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(162),
				Description: "TrapPort is the port traps are sent to on the server. Defaults to 162.",
				Validators:  port,
			},
			"snmp_version": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(versionV2C),
				Description: "SnmpVersion is the SNMP version to talk with SNMP agent. Options: V2C, V3. Defaults to V2C.",
				Validators:  []validator.String{stringvalidator.OneOf(versionV2C, versionV3)},
			},
		},
		Blocks: map[string]schema.Block{
			"read_user":  userBlock("SNMP Read User Info for this cluster"),
			"write_user": userBlock("SNMP Write User Info for this cluster"),
			"trap_user": userBlock("SNMP Trap User Info for this cluster. If omitted, the cluster's default trap user " +
				"(cohesityV2Public or cohesityV3Public) is configured but not tracked in state"),
		},
	}
}

func userBlock(description string) schema.ListNestedBlock {
	return schema.ListNestedBlock{
		Description: description + ". At most one block.",
		Validators:  []validator.List{listvalidator.SizeAtMost(1)},
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"user_name": schema.StringAttribute{
					Optional: true,
					Computed: true,
					Description: "UserName is the user name to access SNMP V2 or SNMP V3 agent. Default is cohesityV2Public " +
						"for SNMP Version V2C and cohesityV3Public for SNMP Version V3",
					Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
				},
				"auth_protocol": schema.StringAttribute{
					Optional: true,
					Description: "AuthProtocol is the authentication protocol for SNMP V3 users: " + strings.Join(authProtocols, ", ") +
						". If omitted, the user has no authentication. Ignored for V2C. Cohesity 7.5 rejects MD5.",
					Validators: []validator.String{stringvalidator.OneOf(authProtocols...)},
				},
				"auth_password": schema.StringAttribute{
					Optional:   true,
					Sensitive:  true,
					Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
					Description: "AuthPassword is the authentication password for SNMP V3 users. The cluster does not return it, " +
						"so changes made outside Terraform are not detected.",
				},
				"priv_protocol": schema.StringAttribute{
					Optional: true,
					Description: "PrivProtocol is the privacy protocol for SNMP V3 users: " + strings.Join(privProtocols, ", ") +
						". Requires auth_protocol. If omitted, the user has no privacy. Ignored for V2C. Cohesity 7.5 rejects DES.",
					Validators: []validator.String{stringvalidator.OneOf(privProtocols...)},
				},
				"priv_password": schema.StringAttribute{
					Optional:   true,
					Sensitive:  true,
					Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
					Description: "PrivPassword is the privacy password for SNMP V3 users. The cluster does not return it, " +
						"so changes made outside Terraform are not detected.",
				},
			},
		},
	}
}

func (r *snmpResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ValidateConfig warns about user settings that are not sent to the cluster.
func (r *snmpResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg snmpModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || cfg.SnmpVersion.IsUnknown() {
		return
	}
	version := cfg.SnmpVersion.ValueString()
	if version == "" {
		version = versionV2C
	}
	for i, users := range [][]userModel{cfg.ReadUser, cfg.WriteUser, cfg.TrapUser} {
		for _, u := range users {
			p := path.Root(userBlockNames[i]).AtListIndex(0)
			switch {
			case version == versionV2C && u.hasSecuritySettings():
				resp.Diagnostics.AddAttributeWarning(p, "SNMP V2C ignores authentication and privacy settings",
					"auth_protocol, auth_password, priv_protocol and priv_password apply only to snmp_version = \"V3\" and are not sent to the cluster.")
			case version == versionV3 && !u.PrivProtocol.IsNull() && u.AuthProtocol.IsNull():
				resp.Diagnostics.AddAttributeWarning(p.AtName("priv_protocol"), "priv_protocol requires auth_protocol",
					"SNMP V3 privacy requires authentication. Without auth_protocol, priv_protocol and priv_password are not sent to the cluster.")
			}
		}
	}
}

func (r *snmpResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan snmpModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg, err := r.put(ctx, plan, operationEnable)
	if err != nil {
		resp.Diagnostics.AddError("Error configuring SNMP", err.Error())
		return
	}
	plan.ID = types.StringValue(fmt.Sprintf("snmp-config-%d", time.Now().Unix()))
	plan.fromAPI(cfg)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *snmpResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state snmpModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.client.V2.SnmpConfig.GetSnmpConfig(snmp_config.NewGetSnmpConfigParamsWithContext(ctx), nil)
	if err != nil {
		resp.Diagnostics.AddError("Error reading SNMP configuration", err.Error())
		return
	}
	if !enabled(got.Payload) {
		resp.State.RemoveResource(ctx)
		return
	}
	state.fromAPI(got.Payload)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *snmpResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state snmpModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg, err := r.put(ctx, plan, operationEnable)
	if err != nil {
		resp.Diagnostics.AddError("Error updating SNMP configuration", err.Error())
		return
	}
	plan.ID = state.ID
	plan.fromAPI(cfg)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *snmpResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state snmpModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.put(ctx, state, operationDisable); err != nil {
		resp.Diagnostics.AddError("Error disabling SNMP",
			err.Error()+"\n\nThe cluster disables SNMP only while the configured server is reachable from it.")
	}
}

func (r *snmpResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// put replaces the cluster's SNMP configuration with m and the given operation.
func (r *snmpResource) put(ctx context.Context, m snmpModel, operation string) (*models.SnmpConfig, error) {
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

func (m snmpModel) version() string {
	if v := m.SnmpVersion.ValueString(); v != "" {
		return v
	}
	return versionV2C
}

func (m snmpModel) toAPI(operation string) *models.SnmpConfig {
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
	// The cluster requires at least one user; like earlier releases, a trap user is always sent.
	if len(m.TrapUser) > 0 {
		body.TrapUser = m.TrapUser[0].toAPI(version)
	} else {
		body.TrapUser = userModel{}.toAPI(version)
	}
	return body
}

func firstUserToAPI(users []userModel, version string) *models.SnmpUser {
	if len(users) == 0 {
		return nil
	}
	return users[0].toAPI(version)
}

func (u userModel) toAPI(version string) *models.SnmpUser {
	name := u.UserName.ValueString()
	if name == "" {
		name = defaultUser[version]
	}
	user := &models.SnmpUser{UserName: &name}
	if version == versionV2C {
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
func (u userModel) effectiveV3() (auth, priv string) {
	auth = u.AuthProtocol.ValueString()
	if auth == "" {
		return "", ""
	}
	return auth, u.PrivProtocol.ValueString()
}

func (u userModel) hasSecuritySettings() bool {
	return !u.AuthProtocol.IsNull() || !u.AuthPassword.IsNull() || !u.PrivProtocol.IsNull() || !u.PrivPassword.IsNull()
}

// fromAPI copies the attributes the cluster returns into m. Only user blocks already in
// m are updated, except after import, when m has no server yet and every user is taken.
func (m *snmpModel) fromAPI(c *models.SnmpConfig) {
	imported := m.Server.IsNull()
	m.Server = types.StringPointerValue(c.Server)
	if c.AgentPort != nil {
		m.AgentPort = types.Int64Value(int64(*c.AgentPort))
	}
	if c.TrapPort != nil {
		m.TrapPort = types.Int64Value(int64(*c.TrapPort))
	}
	if c.Version != nil && *c.Version == apiVersion[versionV3] {
		m.SnmpVersion = types.StringValue(versionV3)
	} else {
		m.SnmpVersion = types.StringValue(versionV2C)
	}
	version := m.version()
	m.ReadUser = mergeUsers(m.ReadUser, c.ReadUser, version, imported)
	m.WriteUser = mergeUsers(m.WriteUser, c.WriteUser, version, imported)
	m.TrapUser = mergeUsers(m.TrapUser, c.TrapUser, version, imported)
}

func mergeUsers(prior []userModel, api *models.SnmpUser, version string, imported bool) []userModel {
	switch {
	case api == nil || api.UserName == nil:
		return nil
	case len(prior) > 0:
		return []userModel{mergeUser(&prior[0], api, version)}
	case imported:
		return []userModel{mergeUser(nil, api, version)}
	default:
		return nil
	}
}

// mergeUser takes the user name from the cluster and keeps passwords, which the cluster
// never returns. For V3, protocols follow the cluster when they differ from what was sent;
// V2C protocols are not stored by the cluster, so the configured values are kept.
func mergeUser(prior *userModel, api *models.SnmpUser, version string) userModel {
	u := userModel{
		AuthProtocol: types.StringNull(),
		AuthPassword: types.StringNull(),
		PrivProtocol: types.StringNull(),
		PrivPassword: types.StringNull(),
	}
	if prior != nil {
		// v2.1.4 state holds "" for values the cluster does not return.
		u = userModel{
			AuthProtocol: nullIfEmpty(prior.AuthProtocol.ValueString()),
			AuthPassword: nullIfEmpty(prior.AuthPassword.ValueString()),
			PrivProtocol: nullIfEmpty(prior.PrivProtocol.ValueString()),
			PrivPassword: nullIfEmpty(prior.PrivPassword.ValueString()),
		}
	}
	u.UserName = types.StringPointerValue(api.UserName)
	if version != versionV3 {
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
