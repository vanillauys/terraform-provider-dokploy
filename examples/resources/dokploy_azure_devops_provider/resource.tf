# Register a personal access token with read access to the code of the
# organization (User settings > Personal access tokens in Azure DevOps).
resource "dokploy_azure_devops_provider" "main" {
  name             = "azure-devops"
  organization_url = "https://dev.azure.com/acme"

  # Write-only: Terraform 1.11 or later. Change the version to send a new token.
  personal_access_token_wo         = var.azure_devops_pat
  personal_access_token_wo_version = 1
}

# Deploy an application from a repository of the organization.
resource "dokploy_application" "api" {
  name           = "api"
  environment_id = dokploy_project.app.production_environment_id

  azure_devops = {
    azure_devops_id = dokploy_azure_devops_provider.main.id
    project         = "platform"
    repository      = "api"
    branch          = "main"
  }
}
