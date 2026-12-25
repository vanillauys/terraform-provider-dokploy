# A key for a CI pipeline. Dokploy returns the key once; Terraform keeps it
# in the state as a sensitive value. Every attribute replaces the key on
# change, so a rename is a rotation.
resource "dokploy_api_key" "ci" {
  name   = "github-actions"
  prefix = "ci"
}

# Hand the key to the pipeline through an output or a secret store.
output "ci_api_key" {
  value     = dokploy_api_key.ci.key
  sensitive = true
}

# A key that expires after 30 days and allows 600 requests per minute.
resource "dokploy_api_key" "review" {
  name                   = "review-bot"
  expires_in             = 30 * 24 * 60 * 60
  rate_limit_enabled     = true
  rate_limit_max         = 600
  rate_limit_time_window = 60 * 1000
}

# A key that only reads. Dokploy v0.32.0 added access.
resource "dokploy_api_key" "dashboard" {
  name = "dashboard"

  access = {
    type = "readOnly"
  }
}

# A key that creates and deletes services in one environment of one project.
# Each set is exact: the project id does not select its environments.
resource "dokploy_api_key" "shop_ci" {
  name = "shop-ci"

  access = {
    type = "custom"
    capabilities = {
      can_create_services = true
      can_delete_services = true
    }
    resources = {
      accessed_projects     = [dokploy_project.shop.id]
      accessed_environments = [dokploy_project.shop.production_environment_id]
    }
  }
}
