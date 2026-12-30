# The variables of an application, as a map. The resource owns the whole
# env text of its target, so the target must not manage `env` itself. An apply
# removes each variable that is not in the map.
resource "dokploy_application" "api" {
  name           = "api"
  environment_id = dokploy_project.app.production_environment_id

  docker = {
    image = "ghcr.io/my-org/api:1.4.2"
  }

  # The application refreshes `env` from the server; without this block it
  # would plan to clear what the map wrote.
  lifecycle {
    ignore_changes = [env]
  }
}

resource "dokploy_environment_variables" "api" {
  application_id = dokploy_application.api.id

  variables = {
    PORT         = "8080"
    LOG_LEVEL    = "info"
    DATABASE_URL = "postgres://app:${var.db_password}@${dokploy_postgres.db.app_name}:5432/app"

    # Dokploy replaces this reference with the variable of the environment.
    # Terraform needs the double dollar sign.
    REGION = "$${{environment.REGION}}"
  }
}

# The variables of an environment. A service in it does not receive them by
# default. It reads one with a reference, such as REGION above.
resource "dokploy_environment_variables" "staging" {
  environment_id = dokploy_environment.staging.id

  variables = {
    REGION        = "eu-west-1"
    FEATURE_FLAGS = "beta"
  }
}
