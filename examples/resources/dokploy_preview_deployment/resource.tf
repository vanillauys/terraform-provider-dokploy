# Run the image tag "pr-42" of an application on its own domain. The
# preview_deployments block of the application holds the settings.
resource "dokploy_application" "api" {
  name           = "api"
  environment_id = dokploy_project.shop.production_environment_id

  docker = {
    image = "ghcr.io/my-org/api:latest"
  }

  preview_deployments = {
    wildcard         = "*.preview.example.com"
    port             = 8080
    https            = true
    certificate_type = "letsencrypt"
  }
}

resource "dokploy_preview_deployment" "candidate" {
  application_id = dokploy_application.api.id
  tag            = "pr-42"
}

output "candidate_url" {
  value = dokploy_preview_deployment.candidate.url
}

# For an application with a git source, deploy a branch. This preview is
# replaced, and thus deployed again, when the environment of the application
# changes.
resource "terraform_data" "web_preview_env" {
  input = dokploy_application.web.preview_deployments.env
}

resource "dokploy_preview_deployment" "staging" {
  application_id = dokploy_application.web.id
  branch         = "staging"

  lifecycle {
    replace_triggered_by = [terraform_data.web_preview_env]
  }
}
