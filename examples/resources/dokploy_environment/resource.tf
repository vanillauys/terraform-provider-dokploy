resource "dokploy_project" "example" {
  name = "example"
}

# Dokploy creates a "production" environment with each project. This adds a
# second environment beside it.
resource "dokploy_environment" "staging" {
  project_id  = dokploy_project.example.id
  name        = "staging"
  description = "Pre-production environment"

  # A service in this environment reads one of these variables with a reference
  # in its own env, for example "LOG_LEVEL=$${{environment.LOG_LEVEL}}".
  env = <<-EOT
    LOG_LEVEL=debug
    FEATURE_FLAGS=beta
  EOT
}
