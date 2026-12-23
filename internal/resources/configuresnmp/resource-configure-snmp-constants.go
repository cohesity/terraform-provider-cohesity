package configuresnmp

import "strings"

// ResourceCohesityConfigureSNMP is the name of the resource, without the provider prefix.
const ResourceCohesityConfigureSNMP = "configure_snmp"

// Field names.
const (
	ConfigureSNMPFieldID           = "id"
	ConfigureSNMPFieldServer       = "server"
	ConfigureSNMPFieldAgentPort    = "agent_port"
	ConfigureSNMPFieldTrapPort     = "trap_port"
	ConfigureSNMPFieldSnmpVersion  = "snmp_version"
	ConfigureSNMPFieldReadUser     = "read_user"
	ConfigureSNMPFieldWriteUser    = "write_user"
	ConfigureSNMPFieldTrapUser     = "trap_user"
	ConfigureSNMPFieldUserName     = "user_name"
	ConfigureSNMPFieldAuthProtocol = "auth_protocol"
	ConfigureSNMPFieldAuthPassword = "auth_password"
	ConfigureSNMPFieldPrivProtocol = "priv_protocol"
	ConfigureSNMPFieldPrivPassword = "priv_password"
)

// Values of snmp_version, and the cluster's operations.
const (
	SnmpVersionV2C = "V2C"
	SnmpVersionV3  = "V3"

	operationEnable  = "kOperationEnable"
	operationDisable = "kOperationDisable"
)

var (
	// AuthProtocols are the values of auth_protocol; the cluster's value is "kAuth" + value.
	AuthProtocols = []string{"MD5", "SHA", "SHA224", "SHA256", "SHA384", "SHA512"}
	// PrivProtocols are the values of priv_protocol; the cluster's value is "kPriv" + value.
	PrivProtocols = []string{"DES", "AES", "AES192", "AES256"}

	apiVersion  = map[string]string{SnmpVersionV2C: "kSnmpV2", SnmpVersionV3: "kSnmpV3"}
	defaultUser = map[string]string{SnmpVersionV2C: "cohesityV2Public", SnmpVersionV3: "cohesityV3Public"}
)

// Descriptions.
const (
	ConfigureSNMPDescResource = "Configures SNMP on the Cohesity cluster. The cluster has a single SNMP configuration: creating this " +
		"resource replaces any existing one, and an existing enabled configuration can be imported with any ID. " +
		"The cluster cannot delete it, so destroying this resource disables SNMP. " +
		"The cluster checks that server is reachable on every change, including when SNMP is disabled, and " +
		"Cohesity 7.5 requires a read_user or write_user."
	ConfigureSNMPDescID          = "Identifier of this configuration in Terraform state."
	ConfigureSNMPDescServer      = "Server is the IP address of Network Management System. It must be reachable from the cluster."
	ConfigureSNMPDescAgentPort   = "AgentPort is the port the cluster's SNMP agent listens on. Defaults to 161."
	ConfigureSNMPDescTrapPort    = "TrapPort is the port traps are sent to on the server. Defaults to 162."
	ConfigureSNMPDescSnmpVersion = "SnmpVersion is the SNMP version to talk with SNMP agent. Options: V2C, V3. Defaults to V2C."
	ConfigureSNMPDescReadUser    = "SNMP Read User Info for this cluster"
	ConfigureSNMPDescWriteUser   = "SNMP Write User Info for this cluster"
	ConfigureSNMPDescTrapUser    = "SNMP Trap User Info for this cluster. If omitted, the cluster's trap user is replaced by the " +
		"default one (cohesityV2Public or cohesityV3Public, without authentication), which is not tracked in state"
	ConfigureSNMPDescUserBlockSuffix = ". At most one block."
	ConfigureSNMPDescUserName        = "UserName is the user name to access SNMP V2 or SNMP V3 agent. Default is cohesityV2Public " +
		"for SNMP Version V2C and cohesityV3Public for SNMP Version V3"
	ConfigureSNMPDescAuthPassword = "AuthPassword is the authentication password for SNMP V3 users. The cluster does not return it, " +
		"so changes made outside Terraform are not detected."
	ConfigureSNMPDescPrivPassword = "PrivPassword is the privacy password for SNMP V3 users. The cluster does not return it, " +
		"so changes made outside Terraform are not detected."
)

var (
	ConfigureSNMPDescAuthProtocol = "AuthProtocol is the authentication protocol for SNMP V3 users: " + strings.Join(AuthProtocols, ", ") +
		". If omitted, the user has no authentication. Ignored for V2C. Cohesity 7.5 rejects MD5."
	ConfigureSNMPDescPrivProtocol = "PrivProtocol is the privacy protocol for SNMP V3 users: " + strings.Join(PrivProtocols, ", ") +
		". Requires auth_protocol. If omitted, the user has no privacy. Ignored for V2C. Cohesity 7.5 rejects DES."
)

// Error summaries and plan warnings.
const (
	ConfigureSNMPErrCreate  = "Error configuring SNMP"
	ConfigureSNMPErrRead    = "Error reading SNMP configuration"
	ConfigureSNMPErrUpdate  = "Error updating SNMP configuration"
	ConfigureSNMPErrDelete  = "Error disabling SNMP"
	ConfigureSNMPHintDelete = "The cluster disables SNMP only while the configured server is reachable from it. If the server " +
		"was retired, set server to an address the cluster can reach and apply before destroying, or remove the resource " +
		"from state with terraform state rm and disable SNMP in the cluster UI."

	ConfigureSNMPWarnV2CSecurity       = "SNMP V2C ignores authentication and privacy settings" // #nosec G101 -- message text, not a credential
	ConfigureSNMPWarnV2CSecurityDetail = "auth_protocol, auth_password, priv_protocol and priv_password apply only to " +
		"snmp_version = \"V3\" and are not sent to the cluster."
	ConfigureSNMPWarnPrivWithoutAuth       = "priv_protocol requires auth_protocol" // #nosec G101 -- message text, not a credential
	ConfigureSNMPWarnPrivWithoutAuthDetail = "SNMP V3 privacy requires authentication. Without auth_protocol, priv_protocol " +
		"and priv_password are not sent to the cluster."
	ConfigureSNMPWarnNoReadWriteUser       = "No read_user or write_user" // #nosec G101 -- message text, not a credential
	ConfigureSNMPWarnNoReadWriteUserDetail = "Cohesity 7.5 rejects an SNMP configuration without a read or write user " +
		"(\"SNMP user info is mandatory\"). Add a read_user or write_user block."
)
