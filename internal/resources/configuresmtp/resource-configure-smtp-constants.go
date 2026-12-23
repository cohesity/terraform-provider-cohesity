package configuresmtp

// ResourceCohesityConfigureSMTP is the name of the resource, without the provider prefix.
const ResourceCohesityConfigureSMTP = "configure_smtp"

// Field names.
const (
	ConfigureSMTPFieldID                 = "id"
	ConfigureSMTPFieldSMTPServer         = "smtp_server"
	ConfigureSMTPFieldPort               = "port"
	ConfigureSMTPFieldSenderEmailAddress = "sender_email_address"
	ConfigureSMTPFieldUsername           = "username"
	ConfigureSMTPFieldPassword           = "password"
	ConfigureSMTPFieldUseSSL             = "use_ssl"
	ConfigureSMTPFieldIsActive           = "is_active"
)

// Descriptions.
const (
	ConfigureSMTPDescResource = "Configures the SMTP server the Cohesity cluster sends email through. The cluster has a single SMTP " +
		"configuration: creating this resource replaces any existing one, and destroying it clears it. " +
		"An existing configuration can be imported with any ID."
	ConfigureSMTPDescID         = "Identifier of this configuration in Terraform state."
	ConfigureSMTPDescSMTPServer = "Specifies the IP address or the FQDN of the SMTP server."
	ConfigureSMTPDescPort       = "Specifies the SMTP port. Usually 465 or 587. For authenticated connection, it is generally 587."
	ConfigureSMTPDescSender     = "This is used for setting Sender field in SMTP header. This has to be in valid email format, and could be " +
		"different from username, and it's a required field if the username is not of valid email address."
	ConfigureSMTPDescUsername = "Specifies the username which will be used to connect to the SMTP server. If username is not " +
		"specified, then it would imply that SMTP server is set up for unauthenticated access."
	ConfigureSMTPDescPassword = "Specifies the password of the SMTP user. This is required if username is specified in the request. " +
		"The cluster does not return it, so changes made outside Terraform are not detected."
	ConfigureSMTPDescUseSSL = "This is set to true when the SMTP server uses SSL/TLS without supporting STARTTLS. " +
		"Typically, this is used for port 465."
	ConfigureSMTPDescIsActive = "Whether the cluster sends email through this configuration. Set to false to pause email " +
		"without removing the configuration. If not set, the cluster's current value is kept (true for a new configuration)."
)

// Error summaries.
const (
	ConfigureSMTPErrCreate = "Error configuring SMTP"
	ConfigureSMTPErrRead   = "Error reading SMTP configuration"
	ConfigureSMTPErrUpdate = "Error updating SMTP configuration"
	ConfigureSMTPErrDelete = "Error clearing SMTP configuration"
)
