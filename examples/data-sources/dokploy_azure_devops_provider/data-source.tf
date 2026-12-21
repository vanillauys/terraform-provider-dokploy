# Look up an Azure DevOps connection that already exists in Dokploy, by name.
data "dokploy_azure_devops_provider" "main" {
  name = "azure-devops"
}

# Deploy a compose service from an Azure DevOps repository through it.
resource "dokploy_compose" "stack" {
  name           = "stack"
  environment_id = dokploy_project.app.production_environment_id

  azure_devops = {
    azure_devops_id = data.dokploy_azure_devops_provider.main.id
    project         = "platform"
    repository      = "stack"
    branch          = "main"
  }
}
