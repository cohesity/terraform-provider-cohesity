package registration

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// RegistrationVMwareModel is the Terraform model of cohesity_registration_vmware.
type RegistrationVMwareModel struct {
	ID                      types.String `tfsdk:"id"`
	Endpoint                types.String `tfsdk:"endpoint"`
	VMwareType              types.String `tfsdk:"vmware_type"`
	Username                types.String `tfsdk:"username"`
	Password                types.String `tfsdk:"password"`
	EnableSSLVerification   types.Bool   `tfsdk:"enable_ssl_verification"`
	CACertificate           types.String `tfsdk:"ca_certificate"`
	CapStreamsPerDatastore  types.Bool   `tfsdk:"cap_streams_per_datastore"`
	NumberOfStreams         types.Int64  `tfsdk:"number_of_streams"`
	EnableLatencyThrottling types.Bool   `tfsdk:"enable_latency_throttling"`
	NewTaskLatency          types.Int64  `tfsdk:"new_task_latency"`
	ActiveTaskLatency       types.Int64  `tfsdk:"active_task_latency"`
	VCenterCredentials      types.List   `tfsdk:"vcenter_credentials"`
}

// VCenterCredentialModel is an element of vcenter_credentials.
type VCenterCredentialModel struct {
	Endpoint types.String `tfsdk:"endpoint"`
	Username types.String `tfsdk:"username"`
	Password types.String `tfsdk:"password"`
}

// vcenterCredentialType is the element type of vcenter_credentials.
var vcenterCredentialType = types.ObjectType{AttrTypes: map[string]attr.Type{
	RegistrationVMwareFieldEndpoint: types.StringType,
	RegistrationVMwareFieldUsername: types.StringType,
	RegistrationVMwareFieldPassword: types.StringType,
}}

// sourceVMwareState is cohesity_source_vmware state written by the SDKv2
// provider. id is the v1 protection source ID; Read accepts it in place of the
// registration ID and replaces it.
type sourceVMwareState struct {
	ID                      string  `json:"id"`
	Endpoint                string  `json:"endpoint"`
	VMwareType              *string `json:"vmware_type"`
	Username                string  `json:"username"`
	Password                *string `json:"password"`
	EnableSSLVerification   *bool   `json:"enable_ssl_verification"`
	CACertificate           *string `json:"ca_certificate"`
	CapStreamsPerDatastore  *bool   `json:"cap_streams_per_datastore"`
	NumberOfStreams         *int64  `json:"number_of_streams"`
	EnableLatencyThrottling *bool   `json:"enable_latency_throttling"`
	NewTaskLatency          *int64  `json:"new_task_latency"`
	ActiveTaskLatency       *int64  `json:"active_task_latency"`
}
