resource "dokploy_project" "example" {
  name = "example"
}

# Inline compose file. Dokploy fetches nothing: the YAML below is the source.
resource "dokploy_compose" "inline" {
  name           = "inline-stack"
  environment_id = dokploy_project.example.production_environment_id
  description    = "Defined entirely in Terraform"

  # Recreate the volumes on each deploy that Terraform starts. The data in
  # the volumes is lost, so keep the default of false for a stateful stack.
  fresh_volumes = false

  # Pull the latest nginx:alpine image on each deploy.
  pull_images = true

  raw = {
    compose_file = <<-YAML
      services:
        web:
          image: nginx:alpine
          ports:
            - "8080:80"
    YAML
  }
}

# From a GitHub App repository. github_id comes from the data source, not
# from a hardcoded opaque id.
data "dokploy_github_provider" "main" {
  name = "my-org"
}

resource "dokploy_compose" "from_github" {
  name           = "github-stack"
  environment_id = dokploy_project.example.production_environment_id

  github = {
    repository = "my-stack"
    owner      = "my-org"
    branch     = "main"
    github_id  = data.dokploy_github_provider.main.id
  }

  compose_path = "./deploy/docker-compose.yml"
  auto_deploy  = true
  trigger_type = "tag"
  trigger_tags = ["v*"] # Dokploy v0.32.1 and later.
}

# From a plain git remote, run as a Docker Swarm stack. Auto-deploy is off,
# because the block does not set auto_deploy.
resource "dokploy_compose" "from_git" {
  name           = "git-stack"
  environment_id = dokploy_project.example.production_environment_id
  compose_type   = "stack"

  git = {
    url    = "https://github.com/my-org/my-stack.git"
    branch = "main"
  }

  env = <<-ENV
    LOG_LEVEL=info
    REGION=eu-west-1
  ENV
}

# Route traffic to one service inside the stack.
resource "dokploy_domain" "web" {
  host         = "example.com"
  compose_id   = dokploy_compose.inline.id
  service_name = "web"
  port         = 80
  https        = true
}

# From a GitLab project, a Bitbucket repository, or a Gitea repository. Each
# block names the provider record that holds the credentials.
resource "dokploy_compose" "from_gitlab" {
  name           = "gitlab-stack"
  environment_id = dokploy_project.example.production_environment_id

  gitlab = {
    gitlab_id      = dokploy_gitlab_provider.main.id
    owner          = "my-group"
    repository     = "my-stack"
    branch         = "main"
    project_id     = 12345678
    path_namespace = "my-group/my-stack"
  }
}

resource "dokploy_compose" "from_gitea" {
  name           = "gitea-stack"
  environment_id = dokploy_project.example.production_environment_id

  gitea = {
    gitea_id   = dokploy_gitea_provider.main.id
    owner      = "acme"
    repository = "my-stack"
    branch     = "main"
  }

  compose_path = "./compose/production.yml"
}

# The deploy webhook of a service, for a CI secret store. Dokploy accepts a
# call only when auto deploy is on.
output "compose_deploy_webhook" {
  value     = "https://dokploy.example.com/api/deploy/compose/${dokploy_compose.from_github.refresh_token}"
  sensitive = true
}
