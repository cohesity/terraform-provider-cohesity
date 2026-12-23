package configuresmtp

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ConfigureSMTPModel is the Terraform model of cohesity_configure_smtp.
type ConfigureSMTPModel struct {
	ID                 types.String `tfsdk:"id"`
	SMTPServer         types.String `tfsdk:"smtp_server"`
	Port               types.Int64  `tfsdk:"port"`
	SenderEmailAddress types.String `tfsdk:"sender_email_address"`
	Username           types.String `tfsdk:"username"`
	Password           types.String `tfsdk:"password"`
	UseSSL             types.Bool   `tfsdk:"use_ssl"`
	IsActive           types.Bool   `tfsdk:"is_active"`
}
