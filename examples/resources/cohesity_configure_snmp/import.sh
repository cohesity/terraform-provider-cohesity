# The cluster has a single SNMP configuration, so any ID imports it; SNMP must be enabled.
# Passwords are not returned by the cluster; set them in configuration and apply after importing.
terraform import cohesity_configure_snmp.snmp snmp-config
