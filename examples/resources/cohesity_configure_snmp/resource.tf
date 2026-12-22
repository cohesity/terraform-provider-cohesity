variable "snmp_auth_password" {
  type      = string
  sensitive = true
}

variable "snmp_priv_password" {
  type      = string
  sensitive = true
}

# The cluster must be able to reach the SNMP manager, even to disable SNMP on destroy.
resource "cohesity_configure_snmp" "snmp" {
  server       = "192.0.2.50"
  snmp_version = "V3"

  read_user {
    user_name     = "cohesity-monitor"
    auth_protocol = "SHA256"
    auth_password = var.snmp_auth_password
    priv_protocol = "AES256"
    priv_password = var.snmp_priv_password
  }

  trap_user {
    user_name     = "cohesity-traps"
    auth_protocol = "SHA256"
    auth_password = var.snmp_auth_password
  }
}
