// Package smtp implements cohesity_configure_smtp, the cluster's SMTP server setting.
package smtp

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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/cohesity/terraform-provider-cohesity/internal/client"
)

var (
	_ resource.Resource                = (*smtpResource)(nil)
	_ resource.ResourceWithConfigure   = (*smtpResource)(nil)
	_ resource.ResourceWithImportState = (*smtpResource)(nil)
)

// NewResource returns the cohesity_configure_smtp resource.
func NewResource() resource.Resource {
	return &smtpResource{}
}

type smtpResource struct {
	client *client.Client
}

type smtpModel struct {
	ID                 types.String `tfsdk:"id"`
	SMTPServer         types.String `tfsdk:"smtp_server"`
	Port               types.Int64  `tfsdk:"port"`
	SenderEmailAddress types.String `tfsdk:"sender_email_address"`
	Username           types.String `tfsdk:"username"`
	Password           types.String `tfsdk:"password"`
	UseSSL             types.Bool   `tfsdk:"use_ssl"`
}

func (r *smtpResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_configure_smtp"
}

func (r *smtpResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		Description: "Configures the SMTP server the Cohesity cluster sends email through. The cluster has a single SMTP " +
			"configuration: creating this resource replaces any existing one, and destroying it clears it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Identifier of this configuration in Terraform state.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"smtp_server": schema.StringAttribute{
				Required:    true,
				Description: "Specifies the IP address or the FQDN of the SMTP server.",
				Validators:  nonEmpty,
			},
			"port": schema.Int64Attribute{
				Required:    true,
				Description: "Specifies the SMTP port. Usually 465 or 587. For authenticated connection, it is generally 587.",
				Validators:  []validator.Int64{int64validator.Between(1, 65535)},
			},
			"sender_email_address": schema.StringAttribute{
				Required: true,
				Description: "This is used for setting Sender field in SMTP header. This has to be in valid email format, and could be " +
					"different from username, and it's a required field if the username is not of valid email address.",
				Validators: nonEmpty,
			},
			"username": schema.StringAttribute{
				Optional: true,
				Description: "Specifies the username which will be used to connect to the SMTP server. If username is not " +
					"specified, then it would imply that SMTP server is set up for unauthenticated access.",
				Validators: nonEmpty,
			},
			"password": schema.StringAttribute{
				Optional:   true,
				Sensitive:  true,
				Validators: nonEmpty,
				Description: "Specifies the password of the SMTP user. This is required if username is specified in the request. " +
					"The cluster does not return it, so changes made outside Terraform are not detected.",
			},
			"use_ssl": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "This is set to true when the SMTP server uses SSL/TLS without supporting STARTTLS. Typically, this is used for port 465.",
			},
		},
	}
}

func (r *smtpResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *smtpResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan smtpModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg, err := r.put(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Error configuring SMTP", err.Error())
		return
	}
	plan.ID = types.StringValue(fmt.Sprintf("smtp-config-%d", time.Now().Unix()))
	plan.fromAPI(cfg)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *smtpResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state smtpModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.client.V2.Platform.GetSMTPConfiguration(platform.NewGetSMTPConfigurationParamsWithContext(ctx), nil)
	if err != nil {
		resp.Diagnostics.AddError("Error reading SMTP configuration", err.Error())
		return
	}
	if !configured(got.Payload) {
		resp.State.RemoveResource(ctx)
		return
	}
	state.fromAPI(got.Payload)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *smtpResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state smtpModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg, err := r.put(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Error updating SMTP configuration", err.Error())
		return
	}
	plan.ID = state.ID
	plan.fromAPI(cfg)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *smtpResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	// Clearing an already empty configuration succeeds, so no existence check is needed.
	if _, err := r.client.V2.Platform.ClearSMTPConfiguration(platform.NewClearSMTPConfigurationParamsWithContext(ctx), nil); err != nil {
		resp.Diagnostics.AddError("Error clearing SMTP configuration", err.Error())
	}
}

func (r *smtpResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// put replaces the cluster's SMTP configuration; fields that are not sent are cleared.
func (r *smtpResource) put(ctx context.Context, m smtpModel) (*models.SMTPConfiguration, error) {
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
	resp, err := r.client.V2.Platform.UpdateSMTPConfiguration(
		platform.NewUpdateSMTPConfigurationParamsWithContext(ctx).WithBody(body), nil)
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

// fromAPI copies the attributes the cluster returns. The password is never returned,
// so the value already in the model is kept; v2.1.4 state may hold "" for it.
func (m *smtpModel) fromAPI(c *models.SMTPConfiguration) {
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
}
