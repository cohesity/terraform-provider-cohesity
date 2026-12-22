# The cluster has a single SMTP configuration, so any ID imports it.
# The password is not returned by the cluster; set it in configuration and apply after importing.
terraform import cohesity_configure_smtp.smtp smtp-config
