resource "dokploy_application" "example" {
  name           = "web"
  environment_id = dokploy_project.example.production_environment_id

  docker = {
    image = "traefik/whoami:v1.10"
  }

  env = <<-EOT
    PORT=80
  EOT

  # Attach the application to more Docker networks. The attachment applies on
  # the next deploy. Replace the placeholder with a network id from your own
  # server before you uncomment the line.
  # network_ids = ["<dokploy-network-id>"]
}

# Preview deployments for each pull request of a GitHub source, a rollback
# image per deploy, and a build on a separate build server. The registry
# stores the rollback images and hands the built image to the application server.
resource "dokploy_application" "with_previews" {
  name           = "web"
  environment_id = dokploy_project.example.production_environment_id

  github = {
    owner      = "my-org"
    repository = "my-app"
    branch     = "main"
    github_id  = data.dokploy_github_provider.main.id
  }

  preview_deployments = {
    enabled  = true
    limit    = 3
    port     = 4321
    https    = true
    wildcard = "*.preview.example.com"
  }

  rollback = {
    enabled     = true
    registry_id = dokploy_registry.main.id
  }

  build_server_id   = dokploy_server.build.id
  build_registry_id = dokploy_registry.main.id
  clean_cache       = true
}

# Deploy each new version tag of a GitHub repository, but no release candidate.
resource "dokploy_application" "on_tag" {
  name           = "api"
  environment_id = dokploy_project.example.production_environment_id

  github = {
    owner        = "my-org"
    repository   = "my-api"
    branch       = "main"
    github_id    = data.dokploy_github_provider.main.id
    trigger_type = "tag"
    trigger_tags = ["v*", "!*-rc*"] # Dokploy v0.32.1 and later.
  }
}

# From a GitLab project. The provider record holds the OAuth application;
# project_id and path_namespace come from the project's settings page.
resource "dokploy_application" "from_gitlab" {
  name           = "api"
  environment_id = dokploy_project.example.production_environment_id

  gitlab = {
    gitlab_id      = dokploy_gitlab_provider.main.id
    owner          = "my-group"
    repository     = "api"
    branch         = "main"
    project_id     = 12345678
    path_namespace = "my-group/api"
  }

  build = {
    type = "nixpacks"
  }
}

# From a Bitbucket repository. repository_slug is the last part of the
# repository URL.
resource "dokploy_application" "from_bitbucket" {
  name           = "worker"
  environment_id = dokploy_project.example.production_environment_id

  bitbucket = {
    bitbucket_id    = dokploy_bitbucket_provider.main.id
    owner           = "acme"
    repository      = "Worker"
    repository_slug = "worker"
    branch          = "main"
  }
}

# From a Gitea repository, built from a subdirectory.
resource "dokploy_application" "from_gitea" {
  name           = "docs"
  environment_id = dokploy_project.example.production_environment_id

  gitea = {
    gitea_id   = dokploy_gitea_provider.main.id
    owner      = "acme"
    repository = "monorepo"
    branch     = "main"
    build_path = "/docs"
  }
}

# Run two tasks with a rolling update policy and a placement constraint. The
# swarm block replaces the top-level replicas attribute: set swarm.mode or
# replicas, not both. Durations are in nanoseconds.
resource "dokploy_application" "swarm" {
  name           = "api"
  environment_id = dokploy_project.example.production_environment_id

  docker = {
    image = "traefik/whoami:v1.10"
  }

  swarm = {
    mode = { replicated = { replicas = 2 } }

    placement = {
      constraints = ["node.role == manager"]
    }

    update_config = {
      parallelism = 1
      order       = "start-first"
    }

    stop_grace_period = 10000000000 # 10 seconds
  }
}

# The deploy webhook of a service, for a CI secret store. Dokploy accepts a
# call only when auto deploy is on.
output "application_deploy_webhook" {
  value     = "https://dokploy.example.com/api/deploy/${dokploy_application.example.refresh_token}"
  sensitive = true
}
