provider "cohesity" {
  cluster_vip      = "cluster.example.com"
  cluster_username = "admin"
  cluster_password = var.cohesity_password
  cluster_domain   = "LOCAL"
  ca_certificate   = file("cluster-ca.pem")
}
