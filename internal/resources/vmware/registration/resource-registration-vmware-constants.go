package registration

// ResourceCohesityRegistrationVMware is the name of the resource, without the provider prefix.
const ResourceCohesityRegistrationVMware = "registration_vmware"

// LegacyResourceSourceVMware is the SDKv2 resource whose state a moved block can move to this resource.
const LegacyResourceSourceVMware = "cohesity_source_vmware"

// EnvPassword is the environment variable read when password is not set.
const EnvPassword = "COHESITY_REGISTRATION_VMWARE_PASSWORD" // #nosec G101 -- environment variable name, not a credential

// Field names. The elements of vcenter_credentials use the endpoint, username and password names.
const (
	RegistrationVMwareFieldID                      = "id"
	RegistrationVMwareFieldEndpoint                = "endpoint"
	RegistrationVMwareFieldVMwareType              = "vmware_type"
	RegistrationVMwareFieldUsername                = "username"
	RegistrationVMwareFieldPassword                = "password"
	RegistrationVMwareFieldEnableSSLVerification   = "enable_ssl_verification"
	RegistrationVMwareFieldCACertificate           = "ca_certificate"
	RegistrationVMwareFieldCapStreamsPerDatastore  = "cap_streams_per_datastore"
	RegistrationVMwareFieldNumberOfStreams         = "number_of_streams"
	RegistrationVMwareFieldEnableLatencyThrottling = "enable_latency_throttling"
	RegistrationVMwareFieldNewTaskLatency          = "new_task_latency"
	RegistrationVMwareFieldActiveTaskLatency       = "active_task_latency"
	RegistrationVMwareFieldVCenterCredentials      = "vcenter_credentials" // #nosec G101 -- attribute name, not a credential
)

// Values of vmware_type.
const (
	VMwareTypeVCenter        = "VCenter"
	VMwareTypeHostSystem     = "HostSystem"
	VMwareTypeVCloudDirector = "VCloudDirector"
)

// Descriptions.
const (
	RegistrationVMwareDescResource = "Registers a VMware vCenter, standalone ESXi host or vCloud Director as a protection source. " +
		"Import with the source registration ID, then set password, ca_certificate and vcenter_credentials in " +
		"configuration: the cluster does not return them."
	RegistrationVMwareDescID         = "Source registration ID assigned by the cluster."
	RegistrationVMwareDescEndpoint   = "Hostname, IP address or URL at which the VMware environment is reachable."
	RegistrationVMwareDescVMwareType = "VMware entity type: VCenter, HostSystem (standalone ESXi) or VCloudDirector. " +
		"Defaults to VCenter. Changing it replaces the source."
	RegistrationVMwareDescUsername = "Username used to access the VMware environment."
	RegistrationVMwareDescPassword = "Password used to access the VMware environment. Can also be set with the " +
		EnvPassword + " environment variable."
	RegistrationVMwareDescEnableSSLVerification = "Whether the cluster verifies the vCenter TLS certificate against ca_certificate. Defaults to false."
	RegistrationVMwareDescCACertificate         = "PEM-encoded CA certificate of the vCenter. Required when enable_ssl_verification is true."
	RegistrationVMwareDescCapStreams            = "Whether concurrent streams per datastore are limited to number_of_streams. Defaults to false."
	RegistrationVMwareDescNumberOfStreams       = "Maximum concurrent streams per datastore when cap_streams_per_datastore is true. Defaults to 1."
	RegistrationVMwareDescLatencyThrottling     = "Whether backups are throttled by datastore latency (VCenter only). Defaults to false."
	RegistrationVMwareDescNewTaskLatency        = "Datastore latency (ms) above which new backup tasks are not started. Defaults to 30."
	RegistrationVMwareDescActiveTaskLatency     = "Datastore latency (ms) above which running backup tasks are throttled. Defaults to 30."
	RegistrationVMwareDescVCenterCredentials    = "Credentials of every vCenter that backs the vCloud Director. Required when vmware_type is " +
		"VCloudDirector, and not allowed otherwise. The cluster does not return them, so changes made outside " +
		"Terraform are not detected."
	RegistrationVMwareDescVCenterEndpoint = "Hostname, IP address or URL at which the vCenter is reachable."
	RegistrationVMwareDescVCenterUsername = "Username used to access the vCenter."
	RegistrationVMwareDescVCenterPassword = "Password used to access the vCenter."
)

// Error summaries and details.
const (
	RegistrationVMwareErrCreate    = "Error registering VMware source"
	RegistrationVMwareErrRead      = "Error reading VMware source"
	RegistrationVMwareErrUpdate    = "Error updating VMware source"
	RegistrationVMwareErrDelete    = "Error unregistering VMware source"
	RegistrationVMwareErrInvalidID = "Invalid source registration ID"
	RegistrationVMwareErrMove      = "Unable to move " + LegacyResourceSourceVMware + " state"

	RegistrationVMwareErrMissingPassword       = "Missing VMware password" // #nosec G101 -- message text, not a credential
	RegistrationVMwareErrMissingPasswordDetail = "Set password or the " + EnvPassword + " environment variable."
	RegistrationVMwareErrMissingCACert         = "Missing CA certificate"
	RegistrationVMwareErrMissingCACertDetail   = "The cluster verifies the vCenter certificate only against ca_certificate, " +
		"so it is required when enable_ssl_verification is true."
	RegistrationVMwareErrUnsupportedThrottling = "Unsupported throttling setting"
	RegistrationVMwareErrLatencyDetail         = "Latency throttling is only supported for vmware_type VCenter."
	RegistrationVMwareErrStreamsDetail         = "Stream limits are not supported for vmware_type VCloudDirector."
	RegistrationVMwareErrUnsupportedSSL        = "Unsupported SSL setting"
	RegistrationVMwareErrUnsupportedSSLDetail  = "Certificate verification is only supported for vmware_type VCenter."
	RegistrationVMwareErrMissingVCenterCreds   = "Missing vCenter credentials"
	RegistrationVMwareErrMissingVCenterDetail  = "The cluster needs the credentials of every vCenter behind a vCloud Director, " +
		"so vcenter_credentials is required when vmware_type is VCloudDirector."
	RegistrationVMwareErrUnsupportedVCenterCreds  = "Unsupported vCenter credentials" // #nosec G101 -- message text, not a credential
	RegistrationVMwareErrUnsupportedVCenterDetail = "vcenter_credentials is only used when vmware_type is VCloudDirector."
)
