resource "cohesity_syslog_server" "syslog" {
  name          = "syslog"
  ip_address    = "192.0.2.10"
  port          = 514
  protocol      = "udp"
  program_names = ["sshd", "cluster_audit"]
}

# Over TLS (the default for tcp), the cluster needs the CA that signed the syslog server's certificate.
resource "cohesity_syslog_server" "syslog_tls" {
  name           = "syslog-tls"
  ip_address     = "192.0.2.11"
  port           = 6514
  protocol       = "tcp"
  ca_certificate = file("syslog-ca.pem")
  program_names  = ["cluster_audit"]
}
