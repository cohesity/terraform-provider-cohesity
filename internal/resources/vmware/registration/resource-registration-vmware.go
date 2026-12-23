// Package registration implements cohesity_registration_vmware, a VMware vCenter, standalone
// ESXi host or vCloud Director registered as a protection source.
package registration

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/cohesity/go-sdk/v2/client/source"
	"github.com/cohesity/go-sdk/v2/models"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/cohesity/terraform-provider-cohesity/internal/client"
)

var (
	_ resource.Resource                   = (*registrationVMwareResource)(nil)
	_ resource.ResourceWithConfigure      = (*registrationVMwareResource)(nil)
	_ resource.ResourceWithImportState    = (*registrationVMwareResource)(nil)
	_ resource.ResourceWithMoveState      = (*registrationVMwareResource)(nil)
	_ resource.ResourceWithValidateConfig = (*registrationVMwareResource)(nil)
)

// Defaults of number_of_streams, and of new_task_latency and active_task_latency.
const (
	defaultNumberOfStreams = 1
	defaultTaskLatency     = 30
)

// vmwareTypes maps vmware_type values to the v2 API registration types.
var vmwareTypes = map[string]string{
	VMwareTypeVCenter:        "kVCenter",
	VMwareTypeHostSystem:     "kStandaloneHost",
	VMwareTypeVCloudDirector: "kvCloudDirector",
}

// NewResource returns the cohesity_registration_vmware resource.
func NewResource() resource.Resource {
	return &registrationVMwareResource{}
}

type registrationVMwareResource struct {
	client *client.Client
}

// Metadata sets the resource type name, cohesity_registration_vmware.
func (r *registrationVMwareResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + ResourceCohesityRegistrationVMware
}

// Schema defines the attributes of cohesity_registration_vmware.
func (r *registrationVMwareResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: RegistrationVMwareDescResource,
		Attributes: map[string]schema.Attribute{
			RegistrationVMwareFieldID: schema.StringAttribute{
				Computed:      true,
				Description:   RegistrationVMwareDescID,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			RegistrationVMwareFieldEndpoint: schema.StringAttribute{
				Required:    true,
				Description: RegistrationVMwareDescEndpoint,
			},
			RegistrationVMwareFieldVMwareType: schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Default:       stringdefault.StaticString(VMwareTypeVCenter),
				Description:   RegistrationVMwareDescVMwareType,
				Validators:    []validator.String{stringvalidator.OneOf(VMwareTypeVCenter, VMwareTypeHostSystem, VMwareTypeVCloudDirector)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			RegistrationVMwareFieldUsername: schema.StringAttribute{
				Required:    true,
				Description: RegistrationVMwareDescUsername,
			},
			RegistrationVMwareFieldPassword: schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Sensitive:     true,
				Description:   RegistrationVMwareDescPassword,
				PlanModifiers: []planmodifier.String{passwordFromEnvironment{}},
			},
			RegistrationVMwareFieldEnableSSLVerification: schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: RegistrationVMwareDescEnableSSLVerification,
			},
			RegistrationVMwareFieldCACertificate: schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: RegistrationVMwareDescCACertificate,
			},
			RegistrationVMwareFieldCapStreamsPerDatastore: schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: RegistrationVMwareDescCapStreams,
			},
			RegistrationVMwareFieldNumberOfStreams: schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(defaultNumberOfStreams),
				Description: RegistrationVMwareDescNumberOfStreams,
				Validators:  []validator.Int64{int64validator.Between(1, 1<<31-1)},
			},
			RegistrationVMwareFieldEnableLatencyThrottling: schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: RegistrationVMwareDescLatencyThrottling,
			},
			RegistrationVMwareFieldNewTaskLatency: schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(defaultTaskLatency),
				Description: RegistrationVMwareDescNewTaskLatency,
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			RegistrationVMwareFieldActiveTaskLatency: schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(defaultTaskLatency),
				Description: RegistrationVMwareDescActiveTaskLatency,
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			RegistrationVMwareFieldVCenterCredentials: schema.ListNestedAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: RegistrationVMwareDescVCenterCredentials,
				Validators:  []validator.List{listvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						RegistrationVMwareFieldEndpoint: schema.StringAttribute{
							Required:    true,
							Description: RegistrationVMwareDescVCenterEndpoint,
						},
						RegistrationVMwareFieldUsername: schema.StringAttribute{
							Required:    true,
							Description: RegistrationVMwareDescVCenterUsername,
						},
						RegistrationVMwareFieldPassword: schema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: RegistrationVMwareDescVCenterPassword,
						},
					},
				},
			},
		},
	}
}

// Configure stores the API client built by the provider. ProviderData is nil while
// configuration is validated, before the provider is configured.
func (r *registrationVMwareResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ValidateConfig rejects configurations the v2 registration API cannot express: no password,
// certificate verification without ca_certificate, vCloud Director without vcenter_credentials,
// and settings that the chosen vmware_type does not support.
func (r *registrationVMwareResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m RegistrationVMwareModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !m.Password.IsUnknown() && m.Password.ValueString() == "" && os.Getenv(EnvPassword) == "" {
		resp.Diagnostics.AddAttributeError(path.Root(RegistrationVMwareFieldPassword),
			RegistrationVMwareErrMissingPassword, RegistrationVMwareErrMissingPasswordDetail)
	}
	if m.EnableSSLVerification.ValueBool() && !m.CACertificate.IsUnknown() && m.CACertificate.ValueString() == "" {
		resp.Diagnostics.AddAttributeError(path.Root(RegistrationVMwareFieldCACertificate),
			RegistrationVMwareErrMissingCACert, RegistrationVMwareErrMissingCACertDetail)
	}

	vmwareType := m.VMwareType.ValueString()
	if m.VMwareType.IsNull() {
		vmwareType = VMwareTypeVCenter
	}
	if vmwareType != VMwareTypeVCenter && m.EnableLatencyThrottling.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root(RegistrationVMwareFieldEnableLatencyThrottling),
			RegistrationVMwareErrUnsupportedThrottling, RegistrationVMwareErrLatencyDetail)
	}
	if vmwareType == VMwareTypeVCloudDirector && m.CapStreamsPerDatastore.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root(RegistrationVMwareFieldCapStreamsPerDatastore),
			RegistrationVMwareErrUnsupportedThrottling, RegistrationVMwareErrStreamsDetail)
	}
	if vmwareType != VMwareTypeVCenter && m.EnableSSLVerification.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root(RegistrationVMwareFieldEnableSSLVerification),
			RegistrationVMwareErrUnsupportedSSL, RegistrationVMwareErrUnsupportedSSLDetail)
	}
	if m.VMwareType.IsUnknown() {
		return
	}
	if vmwareType == VMwareTypeVCloudDirector && m.VCenterCredentials.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root(RegistrationVMwareFieldVCenterCredentials),
			RegistrationVMwareErrMissingVCenterCreds, RegistrationVMwareErrMissingVCenterDetail)
	}
	if vmwareType != VMwareTypeVCloudDirector && !m.VCenterCredentials.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root(RegistrationVMwareFieldVCenterCredentials),
			RegistrationVMwareErrUnsupportedVCenterCreds, RegistrationVMwareErrUnsupportedVCenterDetail)
	}
}

// Create registers the VMware source and stores the registration ID.
func (r *registrationVMwareResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan RegistrationVMwareModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	params, diags := plan.vmwareParams(ctx, nil)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := &models.SourceRegistrationRequestParams{VmwareParams: params}
	body.Environment = strPtr("kVMware")
	result, err := r.client.V2.Source.RegisterProtectionSource(
		source.NewRegisterProtectionSourceParamsWithContext(ctx).WithBody(body), nil)
	if err != nil {
		resp.Diagnostics.AddError(RegistrationVMwareErrCreate, err.Error())
		return
	}
	if result.Payload == nil || result.Payload.ID == nil {
		resp.Diagnostics.AddError(RegistrationVMwareErrCreate, "The cluster did not return a registration ID.")
		return
	}

	plan.ID = types.StringValue(strconv.FormatInt(*result.Payload.ID, 10))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read refreshes endpoint, username, vmware_type and the enabled throttling limits, and removes
// the resource from state when the registration no longer exists.
func (r *registrationVMwareResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state RegistrationVMwareModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, diags := parseID(state.ID)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	reg, err := r.registration(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError(RegistrationVMwareErrRead, err.Error())
		return
	}
	if reg == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	state.ID = types.StringValue(strconv.FormatInt(*reg.ID, 10))
	state.applyRegistration(reg.VmwareParams)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update applies the planned settings, including the credentials, to the registration in place,
// keeping the settings this resource does not manage.
func (r *registrationVMwareResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state RegistrationVMwareModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, diags := parseID(state.ID)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	current, err := r.registration(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError(RegistrationVMwareErrRead, err.Error())
		return
	}
	if current == nil {
		resp.Diagnostics.AddError(RegistrationVMwareErrUpdate, fmt.Sprintf("Source registration %d no longer exists.", id))
		return
	}

	params, diags := plan.vmwareParams(ctx, current.VmwareParams)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := &models.SourceRegistrationUpdateRequestParams{VmwareParams: params}
	c := current.CommonSourceRegistrationReponseParams
	body.AdvancedConfigs = c.AdvancedConfigs
	body.ConnectionID = c.ConnectionID
	body.Connections = c.Connections
	body.ConnectorGroupID = c.ConnectorGroupID
	body.DataSourceConnectionID = c.DataSourceConnectionID
	body.Name = c.Name
	body.ObjectPrivacyPolicy = c.ObjectPrivacyPolicy
	body.Environment = strPtr("kVMware")
	_, err = r.client.V2.Source.UpdateProtectionSourceRegistration(
		source.NewUpdateProtectionSourceRegistrationParamsWithContext(ctx).WithID(id).WithBody(body), nil)
	if err != nil {
		resp.Diagnostics.AddError(RegistrationVMwareErrUpdate, err.Error())
		return
	}

	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete unregisters the source. A registration that no longer exists is not an error.
func (r *registrationVMwareResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state RegistrationVMwareModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, diags := parseID(state.ID)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	_, err := r.client.V2.Source.DeleteProtectionSourceRegistration(
		source.NewDeleteProtectionSourceRegistrationParamsWithContext(ctx).WithID(id), nil)
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError(RegistrationVMwareErrDelete, err.Error())
	}
}

// ImportState imports a registration by its ID. The cluster does not return the password or
// ca_certificate, so they must be set in configuration.
func (r *registrationVMwareResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root(RegistrationVMwareFieldID), req, resp)
}

// MoveState lets a moved block turn cohesity_source_vmware into
// cohesity_registration_vmware without registering the source again.
func (r *registrationVMwareResource) MoveState(context.Context) []resource.StateMover {
	return []resource.StateMover{{StateMover: moveFromSourceVMware}}
}

// moveFromSourceVMware converts cohesity_source_vmware state. It leaves the response empty for
// other source types and providers, which the framework reports as an unsupported move.
func moveFromSourceVMware(ctx context.Context, req resource.MoveStateRequest, resp *resource.MoveStateResponse) {
	if req.SourceTypeName != LegacyResourceSourceVMware || !strings.HasSuffix(req.SourceProviderAddress, "/cohesity") ||
		req.SourceRawState == nil {
		return
	}

	var src sourceVMwareState
	if err := json.Unmarshal(req.SourceRawState.JSON, &src); err != nil {
		resp.Diagnostics.AddError(RegistrationVMwareErrMove, err.Error())
		return
	}
	if _, err := strconv.ParseInt(src.ID, 10, 64); err != nil {
		resp.Diagnostics.AddError(RegistrationVMwareErrMove,
			fmt.Sprintf("Expected a numeric protection source ID, got %q.", src.ID))
		return
	}

	// The SDKv2 provider wrote "" for an unset ca_certificate.
	caCertificate := types.StringPointerValue(src.CACertificate)
	if src.CACertificate != nil && *src.CACertificate == "" {
		caCertificate = types.StringNull()
	}

	target := RegistrationVMwareModel{
		ID:                      types.StringValue(src.ID),
		Endpoint:                types.StringValue(src.Endpoint),
		VMwareType:              types.StringPointerValue(src.VMwareType),
		Username:                types.StringValue(src.Username),
		Password:                types.StringPointerValue(src.Password),
		EnableSSLVerification:   types.BoolPointerValue(src.EnableSSLVerification),
		CACertificate:           caCertificate,
		CapStreamsPerDatastore:  types.BoolPointerValue(src.CapStreamsPerDatastore),
		NumberOfStreams:         types.Int64PointerValue(src.NumberOfStreams),
		EnableLatencyThrottling: types.BoolPointerValue(src.EnableLatencyThrottling),
		NewTaskLatency:          types.Int64PointerValue(src.NewTaskLatency),
		ActiveTaskLatency:       types.Int64PointerValue(src.ActiveTaskLatency),
		VCenterCredentials:      types.ListNull(vcenterCredentialType),
	}
	resp.Diagnostics.Append(resp.TargetState.Set(ctx, &target)...)
}

// registration returns the VMware source registration whose registration ID or
// source ID is id, or nil if there is none. State written by the SDKv2 provider
// holds the source ID, which can differ from the registration ID.
func (r *registrationVMwareResource) registration(ctx context.Context, id int64) (*models.SourceRegistration, error) {
	resp, err := r.client.V2.Source.GetSourceRegistrations(source.NewGetSourceRegistrationsParamsWithContext(ctx), nil)
	if err != nil {
		return nil, err
	}
	if resp.Payload == nil {
		return nil, nil
	}
	for _, reg := range resp.Payload.Registrations {
		if reg == nil || reg.ID == nil || reg.VmwareParams == nil {
			continue
		}
		if *reg.ID == id || (reg.SourceID != nil && *reg.SourceID == id) {
			return reg, nil
		}
	}
	return nil, nil
}

// parseID converts the id attribute to the numeric registration ID.
func parseID(v types.String) (int64, diag.Diagnostics) {
	var diags diag.Diagnostics
	id, err := strconv.ParseInt(v.ValueString(), 10, 64)
	if err != nil {
		diags.AddAttributeError(path.Root(RegistrationVMwareFieldID), RegistrationVMwareErrInvalidID,
			fmt.Sprintf("Expected a numeric source registration ID, got %q.", v.ValueString()))
	}
	return id, diags
}

// passwordFromEnvironment plans the value of COHESITY_REGISTRATION_VMWARE_PASSWORD when password
// is not configured. The SDKv2 provider stored its environment password in state the same way, so
// moved state plans without changes, and a changed environment password is applied.
type passwordFromEnvironment struct{}

func (passwordFromEnvironment) Description(context.Context) string {
	return "Uses the " + EnvPassword + " environment variable when password is not configured."
}

func (m passwordFromEnvironment) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (passwordFromEnvironment) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}
	resp.PlanValue = types.StringNull()
	if p := os.Getenv(EnvPassword); p != "" {
		resp.PlanValue = types.StringValue(p)
	}
}

// password returns the configured password, or the value of COHESITY_REGISTRATION_VMWARE_PASSWORD.
func (m RegistrationVMwareModel) password() *string {
	p := m.Password.ValueString()
	if p == "" {
		p = os.Getenv(EnvPassword)
	}
	return &p
}

// vmwareParams builds the registration request for the configured vmware_type. The CA
// certificate and throttling limits are only sent while their toggles are on.
//
// PUT replaces the whole registration, so an update starts from current, the registration as
// the cluster returns it: settings this resource does not manage, such as datastore
// parameters, free-space thresholds and maxConcurrentBackups, are sent back unchanged. For a
// create, current is nil.
func (m RegistrationVMwareModel) vmwareParams(ctx context.Context, current *models.VmwareSourceRegistrationParams) (*models.VmwareSourceRegistrationParams, diag.Diagnostics) {
	var diags diag.Diagnostics
	if current == nil {
		current = &models.VmwareSourceRegistrationParams{}
	}
	var streams *int32
	if m.CapStreamsPerDatastore.ValueBool() {
		n := int32(m.NumberOfStreams.ValueInt64()) // #nosec G115 -- schema limits the value to int32
		streams = &n
	}

	vmwareType := vmwareTypes[m.VMwareType.ValueString()]
	params := &models.VmwareSourceRegistrationParams{Type: &vmwareType}
	switch m.VMwareType.ValueString() {
	case VMwareTypeHostSystem:
		esxi := models.EsxiRegistrationParams{}
		if current.EsxiParams != nil {
			esxi = *current.EsxiParams
		}
		m.setCommon(&esxi.CommonSourceRegistrationParams)
		esxi.MaxConcurrentStreams = streams
		params.EsxiParams = &esxi
	case VMwareTypeVCloudDirector:
		vcd := models.VcdRegistrationParams{}
		if current.VcdParams != nil {
			vcd = *current.VcdParams
		}
		m.setCommon(&vcd.CommonSourceRegistrationParams)
		var creds []VCenterCredentialModel
		diags.Append(m.VCenterCredentials.ElementsAs(ctx, &creds, false)...)
		vcd.VcenterCredentialInfoList = nil
		for _, c := range creds {
			info := &models.VcenterCredentialInfo{}
			info.Endpoint = c.Endpoint.ValueStringPointer()
			info.Username = c.Username.ValueStringPointer()
			info.Password = c.Password.ValueStringPointer()
			vcd.VcenterCredentialInfoList = append(vcd.VcenterCredentialInfoList, info)
		}
		params.VcdParams = &vcd
	default:
		vc := models.VcenterRegistrationParams{}
		if current.VCenterParams != nil {
			vc = *current.VCenterParams
		}
		m.setCommon(&vc.CommonSourceRegistrationParams)
		vc.CaCert = nil
		if m.EnableSSLVerification.ValueBool() {
			vc.CaCert = m.CACertificate.ValueStringPointer()
		}
		throttling := models.VmwareThrottlingParams{}
		if vc.ThrottlingParams != nil {
			throttling = *vc.ThrottlingParams
		}
		throttling.MaxConcurrentStreams = streams
		throttling.NewTaskLatencyThresholdMsecs, throttling.ActiveTaskLatencyThresholdMsecs = nil, nil
		if m.EnableLatencyThrottling.ValueBool() {
			throttling.NewTaskLatencyThresholdMsecs = m.NewTaskLatency.ValueInt64Pointer()
			throttling.ActiveTaskLatencyThresholdMsecs = m.ActiveTaskLatency.ValueInt64Pointer()
		}
		vc.ThrottlingParams = nil
		if throttling != (models.VmwareThrottlingParams{}) {
			vc.ThrottlingParams = &throttling
		}
		params.VCenterParams = &vc
	}
	return params, diags
}

// setCommon sets the endpoint and credentials, keeping the other common settings of c.
func (m RegistrationVMwareModel) setCommon(c *models.CommonSourceRegistrationParams) {
	c.Endpoint = m.Endpoint.ValueStringPointer()
	c.Username = m.Username.ValueStringPointer()
	c.Password = m.password()
}

// applyRegistration copies what the cluster reports into the model. Stream and
// latency limits are only read while their toggle is on, so configured values
// are kept while a toggle is off. After an import the toggles are null; they are
// then set from the limits the cluster reports, and the limits that are not
// reported take their defaults.
func (m *RegistrationVMwareModel) applyRegistration(p *models.VmwareSourceRegistrationParams) {
	if p.Type != nil {
		for name, wire := range vmwareTypes {
			if wire == *p.Type {
				m.VMwareType = types.StringValue(name)
			}
		}
	}

	var common *models.CommonSourceRegistrationParams
	var streams *int32
	var newLatency, activeLatency *int64
	caCertSet := false
	switch {
	case p.VCenterParams != nil:
		common = &p.VCenterParams.CommonSourceRegistrationParams
		caCertSet = p.VCenterParams.CaCert != nil && *p.VCenterParams.CaCert != ""
		if t := p.VCenterParams.ThrottlingParams; t != nil {
			streams = t.MaxConcurrentStreams
			newLatency, activeLatency = t.NewTaskLatencyThresholdMsecs, t.ActiveTaskLatencyThresholdMsecs
		}
	case p.EsxiParams != nil:
		common = &p.EsxiParams.CommonSourceRegistrationParams
		streams = p.EsxiParams.MaxConcurrentStreams
	case p.VcdParams != nil:
		common = &p.VcdParams.CommonSourceRegistrationParams
	}

	if common != nil {
		if common.Endpoint != nil {
			m.Endpoint = types.StringPointerValue(common.Endpoint)
		}
		if common.Username != nil && !sameUser(m.Username.ValueString(), *common.Username, p.VcdParams != nil) {
			m.Username = types.StringPointerValue(common.Username)
		}
	}
	if m.CapStreamsPerDatastore.IsNull() {
		m.CapStreamsPerDatastore = types.BoolValue(streams != nil && *streams > 0)
	}
	if m.CapStreamsPerDatastore.ValueBool() && streams != nil {
		m.NumberOfStreams = types.Int64Value(int64(*streams))
	}
	if m.EnableLatencyThrottling.IsNull() {
		m.EnableLatencyThrottling = types.BoolValue(newLatency != nil || activeLatency != nil)
	}
	if m.EnableLatencyThrottling.ValueBool() {
		if newLatency != nil {
			m.NewTaskLatency = types.Int64PointerValue(newLatency)
		}
		if activeLatency != nil {
			m.ActiveTaskLatency = types.Int64PointerValue(activeLatency)
		}
	}
	if m.EnableSSLVerification.IsNull() {
		m.EnableSSLVerification = types.BoolValue(caCertSet)
	}
	if m.NumberOfStreams.IsNull() {
		m.NumberOfStreams = types.Int64Value(defaultNumberOfStreams)
	}
	if m.NewTaskLatency.IsNull() {
		m.NewTaskLatency = types.Int64Value(defaultTaskLatency)
	}
	if m.ActiveTaskLatency.IsNull() {
		m.ActiveTaskLatency = types.Int64Value(defaultTaskLatency)
	}
}

// sameUser reports whether returned, the username the cluster reports, names the user configured.
// Usernames are compared ignoring case, and the cluster stores a vCloud Director system
// administrator with its organization, so for vCloud Director user and user@SYSTEM are the same.
func sameUser(configured, returned string, vcd bool) bool {
	return strings.EqualFold(returned, configured) || (vcd && strings.EqualFold(returned, configured+"@system"))
}

// strPtr returns a pointer to s, for optional request fields.
func strPtr(s string) *string { return &s }
