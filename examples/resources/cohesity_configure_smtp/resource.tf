variable "smtp_password" {
  type      = string
  sensitive = true
}

resource "cohesity_configure_smtp" "smtp" {
  smtp_server          = "smtp.example.com"
  port                 = 587
  sender_email_address = "cohesity-alerts@example.com"
  username             = "cohesity-alerts@example.com"
  password             = var.smtp_password
  use_ssl              = false
}
