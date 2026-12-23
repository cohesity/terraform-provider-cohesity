package configuresnmp

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ConfigureSNMPModel is the Terraform model of cohesity_configure_snmp.
type ConfigureSNMPModel struct {
	ID          types.String        `tfsdk:"id"`
	Server      types.String        `tfsdk:"server"`
	AgentPort   types.Int64         `tfsdk:"agent_port"`
	TrapPort    types.Int64         `tfsdk:"trap_port"`
	SnmpVersion types.String        `tfsdk:"snmp_version"`
	ReadUser    []ConfigureSNMPUser `tfsdk:"read_user"`
	WriteUser   []ConfigureSNMPUser `tfsdk:"write_user"`
	TrapUser    []ConfigureSNMPUser `tfsdk:"trap_user"`
}

// ConfigureSNMPUser is one read_user, write_user or trap_user block.
type ConfigureSNMPUser struct {
	UserName     types.String `tfsdk:"user_name"`
	AuthProtocol types.String `tfsdk:"auth_protocol"`
	AuthPassword types.String `tfsdk:"auth_password"`
	PrivProtocol types.String `tfsdk:"priv_protocol"`
	PrivPassword types.String `tfsdk:"priv_password"`
}
