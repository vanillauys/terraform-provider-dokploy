# 1Password Environments, through a service account (Dokploy v0.32.1 and later).
resource "dokploy_vault_provider" "onepassword" {
  name = "onepassword"

  onepassword = {
    # Write-only: Terraform 1.11 or later. Terraform does not write the token to
    # the plan or to the state. Change the version to send a new token.
    service_account_token_wo         = var.onepassword_service_account_token
    service_account_token_wo_version = 1

    # The id of the 1Password Environment, not of a Dokploy environment.
    environment_id = var.onepassword_environment_id
  }

  # Only the listed projects can use the vault provider. With an empty list, no
  # project can use it.
  assignments = [
    {
      project_id = dokploy_project.example.id
      # Omit environment_ids to cover each environment in the project.
      environment_ids = [dokploy_project.example.production_environment_id]
    }
  ]

  # Read the vault before the write, so a wrong token fails the apply and not
  # the next deploy.
  verify_connection = true
}

# Use the variable DATABASE_URL of the 1Password Environment. Dokploy resolves
# the reference at deploy time. The doubled `$$` escapes the Terraform
# interpolation, so Dokploy gets ${{vault.onepassword.DATABASE_URL}}.
resource "dokploy_application" "api" {
  name           = "api"
  environment_id = dokploy_project.example.production_environment_id
  env            = "DATABASE_URL=$${{vault.${dokploy_vault_provider.onepassword.name}.DATABASE_URL}}"

  docker = { image = "ghcr.io/example/api:latest" }
}

# HashiCorp Vault or OpenBao. A reference holds the path and the field, for
# example $${{vault.prod-vault.myapp/prod:DB_PASSWORD}}.
resource "dokploy_vault_provider" "hashicorp" {
  name = "prod-vault"

  hashicorp = {
    url              = "https://vault.example.com:8200"
    token_wo         = var.vault_token
    token_wo_version = 1
    # namespace = "admin"  # Vault Enterprise only.
    # mount     = "secret" # KV version 2 mount path. This is the default.
  }

  assignments = [{ project_id = dokploy_project.example.id }]
}

# Phase.dev (Dokploy v0.30.5 and later).
resource "dokploy_vault_provider" "phase" {
  name = "phase"

  phase = {
    token_wo         = var.phase_token
    token_wo_version = 1
    app_id           = "app_0123456789"
    env              = "production"
    # path    = "/"                     # Server default.
    # api_url = "https://api.phase.dev" # Server default. Set it for a self-hosted Phase.
  }

  assignments = [{ project_id = dokploy_project.example.id }]
}

# AWS Systems Manager Parameter Store (Dokploy v0.30.6 and later). A reference
# holds the full parameter name, for example $${{vault.ssm./myapp/DB_PASSWORD}}.
resource "dokploy_vault_provider" "ssm" {
  name = "ssm"

  aws_parameter_store = {
    region                       = "eu-west-1"
    access_key_id                = var.aws_access_key_id
    secret_access_key_wo         = var.aws_secret_access_key
    secret_access_key_wo_version = 1
    parameter_path               = "/myapp/" # Optional. It must start with `/`.
  }

  assignments = [{ project_id = dokploy_project.example.id }]
}
