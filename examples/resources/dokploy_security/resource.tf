# Basic-auth in front of a staging application. The write-only companion keeps
# the password out of the state (Terraform 1.11 or later). Change the version
# when the password changes, or Terraform does not send the new password.
resource "dokploy_security" "staging_gate" {
  application_id      = dokploy_application.staging.id
  username            = "preview"
  password_wo         = var.staging_password
  password_wo_version = 1
}
