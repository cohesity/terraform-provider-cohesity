package syslogserver

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/cohesity/go-sdk/v2/client/syslog"
	"github.com/cohesity/go-sdk/v2/models"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/cohesity/terraform-provider-cohesity/internal/client"
	"github.com/cohesity/terraform-provider-cohesity/internal/fwvalidators"
)

var (
	_ resource.Resource                   = (*syslogServerResource)(nil)
	_ resource.ResourceWithConfigure      = (*syslogServerResource)(nil)
	_ resource.ResourceWithImportState    = (*syslogServerResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*syslogServerResource)(nil)
	_ resource.ResourceWithValidateConfig = (*syslogServerResource)(nil)
)

// The v2 syslog API answers 202 to create and update, where go-sdk expects 201 and 200.
// Get is mapped too because older clusters also answer it with 202.
var (
	acceptCreate = client.AcceptStatus(http.StatusAccepted, http.StatusCreated)
	acceptOK     = client.AcceptStatus(http.StatusAccepted, http.StatusOK)
)

// NewResource returns the cohesity_syslog_server resource.
func NewResource() resource.Resource {
	return &syslogServerResource{}
}

type syslogServerResource struct {
	client *client.Client
}

type syslogServerModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	IPAddress     types.String `tfsdk:"ip_address"`
	Port          types.Int64  `tfsdk:"port"`
	Protocol      types.String `tfsdk:"protocol"`
	IsEnabled     types.Bool   `tfsdk:"is_enabled"`
	TLSEnabled    types.Bool   `tfsdk:"tls_enabled"`
	CACertificate types.String `tfsdk:"ca_certificate"`
	ProgramNames  types.List   `tfsdk:"program_names"`
}

func (r *syslogServerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_syslog_server"
}

func (r *syslogServerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a syslog server that the Cohesity cluster forwards logs to.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Syslog server ID assigned by the cluster.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Name of the syslog server.",
			},
			"ip_address": schema.StringAttribute{
				Required:    true,
				Description: "IP address of the syslog server.",
				Validators:  []validator.String{fwvalidators.IPAddress()},
			},
			"port": schema.Int64Attribute{
				Required:    true,
				Description: "Port the syslog server listens on.",
				Validators:  []validator.Int64{int64validator.Between(1, 65535)},
			},
			"protocol": schema.StringAttribute{
				Required:    true,
				Description: "Transport protocol: tcp or udp.",
				Validators:  []validator.String{stringvalidator.OneOf("tcp", "udp")},
			},
			"is_enabled": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
				Description: "Whether log forwarding to this server is enabled. Defaults to true.",
			},
			"tls_enabled": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Whether logs are sent over TLS. Only supported with tcp. Defaults to true for tcp and false for udp.",
			},
			"ca_certificate": schema.StringAttribute{
				Required:    true,
				Description: "PEM-encoded CA certificate used to verify the syslog server when TLS is enabled; the cluster requires a CA certificate (CA:TRUE). The cluster does not return it, so changes made outside Terraform are not detected.",
			},
			"program_names": schema.ListAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "List of program names.",
			},
		},
	}
}

func (r *syslogServerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *syslogServerResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var protocol types.String
	var tlsEnabled types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("protocol"), &protocol)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("tls_enabled"), &tlsEnabled)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if protocol.ValueString() == "udp" && tlsEnabled.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("tls_enabled"), "TLS is not supported with udp",
			"The cluster rejects TLS for udp syslog servers. Use protocol = \"tcp\" or set tls_enabled = false.")
	}
}

// ModifyPlan fills in tls_enabled when it is not configured: the prior value is kept
// while the protocol is unchanged, otherwise it follows the protocol.
func (r *syslogServerResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var configured types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("tls_enabled"), &configured)...)
	var protocol types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("protocol"), &protocol)...)
	if resp.Diagnostics.HasError() || !configured.IsNull() || protocol.IsUnknown() {
		return
	}

	if !req.State.Raw.IsNull() {
		var priorTLS types.Bool
		var priorProtocol types.String
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("tls_enabled"), &priorTLS)...)
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("protocol"), &priorProtocol)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if !priorTLS.IsNull() && priorProtocol.Equal(protocol) {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("tls_enabled"), priorTLS)...)
			return
		}
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("tls_enabled"), defaultTLS(protocol.ValueString()))...)
}

func defaultTLS(protocol string) types.Bool {
	return types.BoolValue(protocol == "tcp")
}

func (r *syslogServerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan syslogServerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plan.TLSEnabled.IsUnknown() {
		plan.TLSEnabled = defaultTLS(plan.Protocol.ValueString())
	}

	body, diags := plan.toAPI(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := r.client.V2.Syslog.AddSyslogServer(
		syslog.NewAddSyslogServerParamsWithContext(ctx).WithBody(body), nil, acceptCreate)
	if err != nil {
		resp.Diagnostics.AddError("Error creating syslog server", err.Error())
		return
	}
	if created.Payload == nil || created.Payload.ID == nil {
		resp.Diagnostics.AddError("Error creating syslog server", "The cluster did not return an ID for the new syslog server.")
		return
	}

	plan.ID = types.StringValue(strconv.FormatInt(int64(*created.Payload.ID), 10))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *syslogServerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state syslogServerModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, diags := parseID(state.ID)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	server, found, err := r.get(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading syslog server", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(state.fromAPI(ctx, server)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *syslogServerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state syslogServerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, diags := parseID(state.ID)
	resp.Diagnostics.Append(diags...)
	if plan.TLSEnabled.IsUnknown() {
		plan.TLSEnabled = defaultTLS(plan.Protocol.ValueString())
	}
	body, diags := plan.toAPI(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	body.ID = &id

	_, err := r.client.V2.Syslog.UpdateSyslogServerByID(
		syslog.NewUpdateSyslogServerByIDParamsWithContext(ctx).WithID(id).WithBody(body), nil, acceptOK)
	if err != nil {
		resp.Diagnostics.AddError("Error updating syslog server", err.Error())
		return
	}

	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *syslogServerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state syslogServerModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, diags := parseID(state.ID)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	_, err := r.client.V2.Syslog.RemoveSyslogServer(syslog.NewRemoveSyslogServerParamsWithContext(ctx).WithID(id), nil)
	if err == nil {
		return
	}
	if exists, listErr := r.exists(ctx, id); listErr == nil && !exists {
		return
	}
	resp.Diagnostics.AddError("Error deleting syslog server", err.Error())
}

func (r *syslogServerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// get returns the syslog server with the given ID. The cluster answers a missing ID
// with a 500, so absence is confirmed by listing rather than by the error.
func (r *syslogServerResource) get(ctx context.Context, id int32) (*models.SyslogServer, bool, error) {
	resp, err := r.client.V2.Syslog.GetSyslogServerByID(
		syslog.NewGetSyslogServerByIDParamsWithContext(ctx).WithID(id), nil, acceptOK)
	if err == nil {
		return resp.Payload, true, nil
	}
	exists, listErr := r.exists(ctx, id)
	if listErr != nil || exists {
		return nil, true, err
	}
	return nil, false, nil
}

func (r *syslogServerResource) exists(ctx context.Context, id int32) (bool, error) {
	resp, err := r.client.V2.Syslog.GetSyslogServers(syslog.NewGetSyslogServersParamsWithContext(ctx), nil, acceptOK)
	if err != nil {
		return false, err
	}
	for _, s := range resp.Payload.SyslogServers {
		if s.ID != nil && *s.ID == id {
			return true, nil
		}
	}
	return false, nil
}

func parseID(v types.String) (int32, diag.Diagnostics) {
	var diags diag.Diagnostics
	id, err := strconv.ParseInt(v.ValueString(), 10, 32)
	if err != nil {
		diags.AddAttributeError(path.Root("id"), "Invalid syslog server ID",
			fmt.Sprintf("Expected a numeric syslog server ID, got %q.", v.ValueString()))
	}
	return int32(id), diags
}

func (m syslogServerModel) toAPI(ctx context.Context) (*models.SyslogServer, diag.Diagnostics) {
	programNames := []string{}
	diags := m.ProgramNames.ElementsAs(ctx, &programNames, false)
	port := int32(m.Port.ValueInt64()) // #nosec G115 -- schema validates 1-65535
	return &models.SyslogServer{
		Name:            m.Name.ValueStringPointer(),
		IP:              m.IPAddress.ValueStringPointer(),
		Port:            &port,
		Protocol:        m.Protocol.ValueStringPointer(),
		Enabled:         m.IsEnabled.ValueBoolPointer(),
		IsTLSEnabled:    m.TLSEnabled.ValueBoolPointer(),
		CaCertificate:   m.CACertificate.ValueStringPointer(),
		ProgramNameList: programNames,
	}, diags
}

// fromAPI copies the attributes the cluster returns. ca_certificate is never
// returned, so the value already in state is kept.
func (m *syslogServerModel) fromAPI(ctx context.Context, s *models.SyslogServer) diag.Diagnostics {
	m.Name = types.StringPointerValue(s.Name)
	m.IPAddress = types.StringPointerValue(s.IP)
	if s.Port != nil {
		m.Port = types.Int64Value(int64(*s.Port))
	} else {
		m.Port = types.Int64Null()
	}
	m.Protocol = types.StringPointerValue(s.Protocol)
	m.IsEnabled = types.BoolPointerValue(s.Enabled)
	m.TLSEnabled = types.BoolPointerValue(s.IsTLSEnabled)

	programNames := s.ProgramNameList
	if programNames == nil {
		programNames = []string{}
	}
	list, diags := types.ListValueFrom(ctx, types.StringType, programNames)
	m.ProgramNames = list
	return diags
}
