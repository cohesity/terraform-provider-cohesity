package syslogserver

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// SyslogServerModel is the Terraform model of cohesity_syslog_server.
type SyslogServerModel struct {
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
