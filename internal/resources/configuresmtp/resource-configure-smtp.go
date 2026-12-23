// Package configuresmtp implements cohesity_configure_smtp, the cluster's SMTP server setting.
package configuresmtp

import (
	"context"
	"fmt"
	"time"

	"github.com/cohesity/go-sdk/v2/client/platform"
	"github.com/cohesity/go-sdk/v2/models"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/cohesity/terraform-provider-cohesity/internal/client"
)

var (
	_ resource.Resource                = (*configureSMTPResource)(nil)
	_ resource.ResourceWithConfigure   = (*configureSMTPResource)(nil)
	_ resource.ResourceWithImportState = (*configureSMTPResource)(nil)
)

// NewResource returns the cohesity_configure_smtp resource.
func NewResource() resource.Resource {
	return &configureSMTPResource{}
}

type configureSMTPResource struct {
	client *client.Client
}

func (r *configureSMTPResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + ResourceCohesityConfigureSMTP
}

func (r *configureSMTPResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		Description: ConfigureSMTPDescResource,
		Attributes: map[string]schema.Attribute{
			ConfigureSMTPFieldID: schema.StringAttribute{
				Computed:      true,
				Description:   ConfigureSMTPDescID,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			ConfigureSMTPFieldSMTPServer: schema.StringAttribute{
				Required:    true,
				Description: ConfigureSMTPDescSMTPServer,
				Validators:  nonEmpty,
			},
			ConfigureSMTPFieldPort: schema.Int64Attribute{
				Required:    true,
				Description: ConfigureSMTPDescPort,
				Validators:  []validator.Int64{int64validator.Between(1, 65535)},
			},
			ConfigureSMTPFieldSenderEmailAddress: schema.StringAttribute{
				Required:    true,
				Description: ConfigureSMTPDescSender,
				Validators:  nonEmpty,
			},
			ConfigureSMTPFieldUsername: schema.StringAttribute{
				Optional:    true,
				Description: ConfigureSMTPDescUsername,
				Validators:  nonEmpty,
			},
			ConfigureSMTPFieldPassword: schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: ConfigureSMTPDescPassword,
				Validators:  nonEmpty,
			},
			ConfigureSMTPFieldUseSSL: schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: ConfigureSMTPDescUseSSL,
			},
			ConfigureSMTPFieldIsActive: schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Description:   ConfigureSMTPDescIsActive,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *configureSMTPResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *configureSMTPResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ConfigureSMTPModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg, err := r.put(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError(ConfigureSMTPErrCreate, err.Error())
		return
	}
	plan.ID = types.StringValue(fmt.Sprintf("smtp-config-%d", time.Now().Unix()))
	plan.fromAPI(cfg)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *configureSMTPResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ConfigureSMTPModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.client.V2.Platform.GetSMTPConfiguration(platform.NewGetSMTPConfigurationParamsWithContext(ctx), nil)
	if err != nil {
		resp.Diagnostics.AddError(ConfigureSMTPErrRead, err.Error())
		return
	}
	if !configured(got.Payload) {
		resp.State.RemoveResource(ctx)
		return
	}
	state.fromAPI(got.Payload)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *configureSMTPResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ConfigureSMTPModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg, err := r.put(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError(ConfigureSMTPErrUpdate, err.Error())
		return
	}
	plan.ID = state.ID
	plan.fromAPI(cfg)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *configureSMTPResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	// Clearing an already empty configuration succeeds, so no existence check is needed.
	if _, err := r.client.V2.Platform.ClearSMTPConfiguration(platform.NewClearSMTPConfigurationParamsWithContext(ctx), nil); err != nil {
		resp.Diagnostics.AddError(ConfigureSMTPErrDelete, err.Error())
	}
}

func (r *configureSMTPResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root(ConfigureSMTPFieldID), req, resp)
}

// put replaces the cluster's SMTP configuration; fields that are not sent are cleared,
// except isActive, which the cluster sets to true.
func (r *configureSMTPResource) put(ctx context.Context, m ConfigureSMTPModel) (*models.SMTPConfiguration, error) {
	resp, err := r.client.V2.Platform.UpdateSMTPConfiguration(
		platform.NewUpdateSMTPConfigurationParamsWithContext(ctx).WithBody(m.toAPI()), nil)
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

// configured reports whether the cluster has an SMTP configuration. The cluster answers
// "null" when it has none, which go-sdk decodes as an empty struct.
func configured(c *models.SMTPConfiguration) bool {
	return c != nil && c.Hostname != ""
}

func (m ConfigureSMTPModel) toAPI() *models.UpdateSMTPParams {
	body := &models.UpdateSMTPParams{
		SMTPConfiguration: models.SMTPConfiguration{
			Hostname:           m.SMTPServer.ValueString(),
			Port:               int32(m.Port.ValueInt64()), // #nosec G115 -- schema validates 1-65535
			SenderEmailAddress: m.SenderEmailAddress.ValueStringPointer(),
			Username:           m.Username.ValueStringPointer(),
			UseSSL:             m.UseSSL.ValueBoolPointer(),
		},
		Password: m.Password.ValueStringPointer(),
	}
	// Unknown on create when not configured: let the cluster choose.
	if !m.IsActive.IsUnknown() {
		body.IsActive = m.IsActive.ValueBoolPointer()
	}
	return body
}

// fromAPI copies the attributes the cluster returns. The password is never returned,
// so the value already in the model is kept; v2.1.4 state may hold "" for it.
func (m *ConfigureSMTPModel) fromAPI(c *models.SMTPConfiguration) {
	if m.Password.ValueString() == "" {
		m.Password = types.StringNull()
	}
	m.SMTPServer = types.StringValue(c.Hostname)
	m.Port = types.Int64Value(int64(c.Port))
	m.SenderEmailAddress = types.StringPointerValue(c.SenderEmailAddress)
	// v2.1.4 sends username "" when it is not set, and the cluster stores it.
	m.Username = types.StringNull()
	if c.Username != nil && *c.Username != "" {
		m.Username = types.StringValue(*c.Username)
	}
	m.UseSSL = types.BoolValue(c.UseSSL != nil && *c.UseSSL)
	m.IsActive = types.BoolValue(c.IsActive == nil || *c.IsActive)
}
