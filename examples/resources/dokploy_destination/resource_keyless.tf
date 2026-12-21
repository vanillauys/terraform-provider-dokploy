# A destination without keys uses the IAM role or the environment
# credentials of the machine that runs the backup (Dokploy v0.31.13). For a
# backup on the Dokploy host, the instance owner must also grant the host
# credentials to the organization.
resource "dokploy_destination" "s3_iam" {
  name          = "s3-iam"
  provider_name = "AWS"
  endpoint      = "https://s3.eu-west-1.amazonaws.com"
  bucket        = "acme-backups"
  region        = "eu-west-1"
}

resource "dokploy_web_server_settings" "this" {
  s3_env_auth = true
}
