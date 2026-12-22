package syslogserver

// ResourceCohesitySyslogServer is the name of the resource, without the provider prefix.
const ResourceCohesitySyslogServer = "syslog_server"

// Field names.
const (
	SyslogServerFieldID            = "id"
	SyslogServerFieldName          = "name"
	SyslogServerFieldIPAddress     = "ip_address"
	SyslogServerFieldPort          = "port"
	SyslogServerFieldProtocol      = "protocol"
	SyslogServerFieldIsEnabled     = "is_enabled"
	SyslogServerFieldTLSEnabled    = "tls_enabled"
	SyslogServerFieldCACertificate = "ca_certificate"
	SyslogServerFieldProgramNames  = "program_names"
)

// Values of protocol.
const (
	ProtocolTCP = "tcp"
	ProtocolUDP = "udp"
)

// Descriptions.
const (
	SyslogServerDescResource = "Manages a syslog server that the Cohesity cluster forwards logs to. With tcp, the cluster " +
		"checks that the server is reachable whenever forwarding is enabled. " +
		"Import with the numeric ID the cluster assigned to the server."
	SyslogServerDescID         = "Syslog server ID assigned by the cluster."
	SyslogServerDescName       = "Name of the syslog server."
	SyslogServerDescIPAddress  = "IP address of the syslog server."
	SyslogServerDescPort       = "Port the syslog server listens on."
	SyslogServerDescProtocol   = "Transport protocol: tcp or udp."
	SyslogServerDescIsEnabled  = "Whether log forwarding to this server is enabled. Defaults to true."
	SyslogServerDescTLSEnabled = "Whether logs are sent over TLS. Only supported with tcp. Defaults to true for tcp and false for udp."
	SyslogServerDescCACert     = "PEM-encoded CA certificate used to verify the syslog server. Required when TLS is enabled; " +
		"the cluster requires a CA certificate (CA:TRUE). The cluster does not return it, so changes made outside Terraform are not detected."
	SyslogServerDescProgramNames = "Programs whose logs are forwarded, for example sshd or cluster_audit. Valid names are defined by the cluster."
)

// Error summaries.
const (
	SyslogServerErrCreate    = "Error creating syslog server"
	SyslogServerErrRead      = "Error reading syslog server"
	SyslogServerErrUpdate    = "Error updating syslog server"
	SyslogServerErrDelete    = "Error deleting syslog server"
	SyslogServerErrInvalidID = "Invalid syslog server ID"

	SyslogServerErrUDPWithTLS       = "TLS is not supported with udp" // #nosec G101 -- message text, not a credential
	SyslogServerErrUDPWithTLSDetail = "The cluster rejects TLS for udp syslog servers. Use protocol = \"tcp\" or set tls_enabled = false."
	SyslogServerErrTLSWithoutCA     = "ca_certificate is required when TLS is enabled"
	SyslogServerErrTLSWithoutCADtl  = "TLS is enabled (the default for tcp), so the cluster needs the CA certificate that signed " +
		"the syslog server's certificate. Set ca_certificate, or set tls_enabled = false."
)
