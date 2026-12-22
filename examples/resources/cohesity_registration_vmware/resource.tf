# Registers a vCenter. The password is read from the
# COHESITY_REGISTRATION_VMWARE_PASSWORD environment variable when the password
# argument is not set, which keeps it out of the configuration.
resource "cohesity_registration_vmware" "vcenter" {
  endpoint    = "vc.example.com"
  username    = "administrator@vsphere.local"
  vmware_type = "VCenter"

  # Optional: verify the vCenter certificate.
  enable_ssl_verification = true
  ca_certificate          = file("vcenter-ca.pem")

  # Optional: limit concurrent streams per datastore and throttle by latency.
  cap_streams_per_datastore = true
  number_of_streams         = 5
  enable_latency_throttling = true
  new_task_latency          = 110
  active_task_latency       = 120
}

# Registers a vCloud Director. The cluster also needs the credentials of every
# vCenter that backs it.
resource "cohesity_registration_vmware" "vcd" {
  endpoint    = "vcd.example.com"
  username    = "administrator"
  password    = "password"
  vmware_type = "VCloudDirector"

  vcenter_credentials = [
    {
      endpoint = "vc1.example.com"
      username = "administrator@vsphere.local"
      password = "password"
    },
  ]
}