---
page_title: "Upgrade guide"
subcategory: ""
description: |-
  What each release since v0.11.0 needs from your configuration. No release after v0.11 has a breaking change.
---

# Upgrade guide

## Upgrade to v1.19

v1.19.0 has nothing breaking. A v1.18 configuration and state load with an
empty plan. v1.19.0 targets Dokploy v0.32.3.

1. Update the version constraint to `~> 1.19`.
2. Run `terraform init -upgrade`.
3. Run `terraform plan`. The plan must be empty.

Two rules of the Dokploy server changed. They apply with each provider
version:

- Dokploy v0.32.2 or later accepts only an `https://` link or a `data:image/`
  URI as the `icon` of `dokploy_application` and `dokploy_compose`. If your
  configuration has an icon name, for example `lucide:rocket`, the next change
  of that resource fails with HTTP 400. Dokploy never showed an icon for such a
  name. Replace the value, or remove `icon`.
- Dokploy v0.32.3 or later does not delete a project that still has services.
  If a project has a service that Terraform does not manage, delete that
  service before you destroy the `dokploy_project`.

If you already run Dokploy v0.32.3 and set one of the new values in the
Dokploy UI, the first plan is not empty: it removes the value. To keep it, set
the attribute in your configuration before you apply.

v1.19.0 adds these attributes:

- `icon` on `dokploy_project`. It needs Dokploy v0.32.2.
- `swarm.health_check.start_interval` on `dokploy_application` and the six
  database resources. It needs Dokploy v0.32.3.

## Upgrade to v1.18

v1.18.0 has nothing breaking for a configuration that works. A v1.17
configuration and state load with an empty plan. v1.18.0 targets Dokploy
v0.32.1.

1. Update the version constraint to `~> 1.18`.
2. Run `terraform init -upgrade`.
3. Run `terraform plan`. The plan must be empty.

The plan now shows an error for these configurations. v1.17 applied them, but
Dokploy cannot run them:

| Resource | Configuration | Correction |
|----------|---------------|------------|
| `dokploy_schedule` | `schedule_type` is `server` or `dokploy-server`, and `script` is not set | Set `script`. Dokploy ignores `command` for these two, so the job did nothing. You can remove `command`. |
| `dokploy_schedule` | `schedule_type` is `compose`, and `service_name` is not set | Set `service_name`. |
| `dokploy_backup` | `service_type` is `compose`, and `service_name` is not set | Set `service_name`. |
| `dokploy_backup` | `compose_database_type` is `libsql` | Use `dokploy_volume_backup`. |
| `dokploy_volume_backup` | `turn_off` is `true` for a database | Remove `turn_off`. |
| `dokploy_volume_backup` | `turn_off` is `true` for a compose service, and `service_name` is not set | Set `service_name`. |
| `dokploy_application` | `build.type` is `railpack`, and `build.railpack_version` is not set | Set `railpack_version`. |

Three behaviors change:

- A new `database_password` now reaches a running PostgreSQL, MySQL, MariaDB,
  or MongoDB database. If an earlier release changed the password of a
  database with data, that database still has its old password. See
  [A new database password](deploy-semantics#a-new-database-password).
- A change of `replicas`, `command`, `args`, a CPU or memory setting, a
  registry, or the build server of `dokploy_application` now starts a deploy.
- A change of only `name`, `description`, `icon`, or `assigned_to` of
  `dokploy_compose` or `dokploy_libsql` no longer starts a deploy.

If you already run Dokploy v0.32.1 and set tag patterns in the Dokploy UI,
the first plan is not empty: it removes the patterns, and each tag then starts
a deploy. To keep them, set `trigger_tags` in your configuration before you
apply.

v1.18.0 adds these features. Each one needs Dokploy v0.32.1:

- `github.trigger_tags` on `dokploy_application`, and `trigger_tags` on
  `dokploy_compose`.
- The database targets of `dokploy_schedule`, for example
  `schedule_type = "postgres"`.
- The `onepassword` block on `dokploy_vault_provider`.

## Upgrade to v1.17

v1.17.0 has nothing breaking. A v1.16 configuration and state load with an
empty plan. v1.17.0 targets Dokploy v0.32.0, the same version as v1.16.0. It
adds `headers` to the provider configuration, for a server
[behind a proxy such as Cloudflare Access](getting-started#a-server-behind-cloudflare-access).

1. Update the version constraint to `~> 1.17`.
2. Run `terraform init -upgrade`.
3. Run `terraform plan`. The plan must be empty.

## Upgrade to v1.16

v1.16.0 has nothing breaking for the configuration. A v1.15 state loads with
an empty plan: the first refresh reads `mcp_enabled` as `false`. v1.16.0
targets Dokploy v0.32.0.

1. Update the version constraint to `~> 1.16`.
2. Run `terraform init -upgrade`.
3. Run `terraform plan`. The plan must be empty.
4. Upgrade Dokploy to v0.32.0.

Upgrade the provider before you upgrade Dokploy. Dokploy v0.32.0 removed
fields that v1.15.0 reads back. With v1.15.0, an apply that sets one of them
fails, and `auto_renew = true` replaces the certificate.

If you already run Dokploy v0.32.0 and changed a new setting in the Dokploy
UI, the first plan is not empty. It turns off the MCP server and removes the
project filter of a notification. To keep them, set `mcp_enabled` and
`project_ids` in your configuration before you apply.

These attributes have no effect on Dokploy v0.32.0 or later. They print a
deprecation warning, and v2.0.0 removes them. Remove them from your
configuration:

- `auto_renew` on `dokploy_certificate`.
- `description` on `dokploy_server` and `dokploy_schedule`.
- `title` and `subtitle` on `dokploy_application`.
- The same attributes on the data sources, and `is_registered` on the
  `dokploy_user` data source.

v1.16.0 adds the `dokploy_preview_deployment` resource and these attributes.
Each one needs Dokploy v0.32.0:

- `project_ids` on the twelve notification resources.
- `access` on `dokploy_api_key`, for a key that only reads or that has a list
  of capabilities.
- `preview_deployments.isolated_volumes` on `dokploy_application`. The Dokploy
  upgrade stores `false` on each existing application, and a new application
  gets `true`. The provider keeps the stored value until you set the attribute.
- `mcp_enabled` on `dokploy_web_server_settings`.
- `verify_connection` on `dokploy_server`.

## Upgrade to v1.15

v1.15.0 has nothing breaking for the configuration. A v1.14 state loads with
an empty plan: the first refresh reads `s3_env_auth` as `false`. v1.15.0
targets Dokploy v0.31.13. It adds the `dokploy_azure_devops_provider`
resource and data source, the `azure_devops` source block on
`dokploy_application` and `dokploy_compose`, destinations without keys, and
`s3_env_auth` on `dokploy_web_server_settings`. An older server rejects each
of them.

1. Update the version constraint to `~> 1.15`.
2. Run `terraform init -upgrade`.
3. Run `terraform plan`. The plan must be empty.

`dokploy_destination` now accepts a configuration without `access_key` and
`secret_access_key`. If you remove both from an existing destination, the
next apply clears the keys on the server, and the backups use the IAM role
or the environment credentials. Before v1.15.0, the provider required the
keys.

## Upgrade to v1.14

v1.14.0 has nothing breaking for the configuration. A v1.13 state loads with
an empty plan: the first refresh reads the new `assigned_to` and
`sign_in_requirement` values. v1.14.0 targets Dokploy v0.31.12. It adds
`assigned_to` on the project, the environment, and each service,
`service_networks.attach_dokploy_network` on `dokploy_compose` (Dokploy
v0.31.9), and the `dokploy_organization_sign_in_requirement` resource
(Dokploy v0.31.11). An older server rejects a configured `assigned_to` and
the new resource, and does not store `attach_dokploy_network`.

1. Update the version constraint to `~> 1.14`.
2. Run `terraform init -upgrade`.
3. Run `terraform plan`. The plan must be empty.

Since Dokploy v0.31.9, the removal of a user, for example the destroy of a
`dokploy_user`, gives the git providers of that user to the owner of the
organization. Before v0.31.9, Dokploy deleted them, and each service that
deployed from them lost its source.

## Upgrade to v1.13

v1.13.0 has nothing breaking for the configuration. A v1.12 state loads with
an empty plan. v1.13.0 targets Dokploy v0.31.8. It adds `swarm.log_driver` on
`dokploy_application` and the six database resources (Dokploy v0.31.7), and
backup encryption on `dokploy_destination` (Dokploy v0.31.8). An older server
rejects these attributes.

1. Update the version constraint to `~> 1.13`.
2. Run `terraform init -upgrade`.
3. Run `terraform plan`. The plan must be empty.

## Upgrade to v1.12

v1.12.0 has nothing breaking for the configuration. A v1.11 state loads with
an empty plan. v1.12.0 adds the read-only `refresh_token` on
`dokploy_application` and `dokploy_compose`. v1.12.1 targets Dokploy v0.31.6.

1. Update the version constraint to `~> 1.12`.
2. Run `terraform init -upgrade`.
3. Run `terraform plan`. The plan must be empty.

Since Dokploy v0.31.5, a new `dokploy_user` password must have an uppercase
letter, a lowercase letter, a digit, and a special character. Dokploy rejects
a weaker password when it creates the user. An existing user does not change.

## Upgrade to v1.11

v1.11.0 has nothing breaking for the configuration. A v1.10 state loads with
an empty plan. v1.11.0 targets Dokploy v0.31.0. Upgrade the provider when you
upgrade Dokploy, because v1.10.1 fails on v0.31.0 for `dokploy_libsql` and
`dokploy_ai`.

1. Update the version constraint to `~> 1.11`.
2. Run `terraform init -upgrade`.
3. Run `terraform plan`. The plan must be empty.

Dokploy v0.31.0 returns the `api_key` of `dokploy_ai` masked. The provider
keeps the value from your configuration. An import of `dokploy_ai` leaves
`api_key` null, so set it in the configuration after the import.

## Upgrade to v1.10

v1.10.0 has nothing breaking. A v1.9 state loads with an empty plan.

1. Update the version constraint to `~> 1.10`.
2. Run `terraform init -upgrade`.
3. Run `terraform plan`. The plan must be empty.

v1.10.0 adds `delete_volumes` on `dokploy_compose`. The default is `true`, so
`terraform destroy` still deletes the volumes of the stack. Set it to `false`
to keep the volumes.

Two behaviors change:

- A change of only `deploy_on_change`, `deployment_timeout`,
  `fresh_volumes`, or `delete_volumes` on `dokploy_compose` or
  `dokploy_libsql` does not call Dokploy and does not deploy.
- The `environments` list of `dokploy_project` has a fixed order. The default
  environment is first, then the others sort by name. The first refresh can
  show the list in the new order. It is not a change to your resources.

v1.10.1 changes how a refresh treats a 404. The provider removes a resource
from the state only when Dokploy confirms that the record is gone. A 404 from
a reverse proxy or a wrong endpoint is now an error, and the state stays as
it was.

## Upgrade to v1.9

v1.9.0 has nothing breaking. Each new attribute is optional, so a v1.8.0
state loads with an empty plan.

1. Update the version constraint to `~> 1.9`.
2. Run `terraform init -upgrade`.
3. Run `terraform plan`. The plan must be empty.

v1.9.0 adds four things:

- The `dokploy_web_server_settings` resource for the Dokploy host: the
  dashboard domain, the server IP, the Docker and access-log cleanup, and the
  build concurrency. Declare it once. `terraform destroy` removes it from the
  state only.
- The `dokploy_patch` resource and data source: a file change that Dokploy
  applies to the repository of a service before each build.
- `shared_with_organization` on the GitLab, Bitbucket, and Gitea providers.
  If you omit it, the provider keeps the value that the server holds.
- `icon` on `dokploy_application`.

One behavior changes, and it removes a risk. **A change of `environment_id`
now moves the service in place.** Before v1.9.0, the change destroyed the
service and created a new one, and a database lost its data. Now the plan
shows an update, Dokploy moves the record, and the container, its volumes,
and `app_name` stay. The move does not deploy. This applies to
`dokploy_application`, `dokploy_compose`, `dokploy_libsql`, and the five
classic databases.

## Upgrade to v1.8

v1.8.0 has nothing breaking. Each new attribute is `Optional` with no default,
so a v1.7.0 state loads with an empty plan. The changes from v1.1.0 to v1.7.0
are in the [changelog](changelog).

1. Update the version constraint to `~> 1.8`.
2. Run `terraform init -upgrade`.
3. Run `terraform plan`. The plan must be empty.

v1.8.0 adds four things:

- `swarm` on `dokploy_application` and on the six database resources. The
  block models the Docker Swarm service specification. A configuration
  without the block keeps the null that Dokploy stores. See the
  [usage example](usage-examples#a-highly-available-application-with-swarm-settings).
- `verify_connection` on 18 resources. `null` and `false` both skip the test.
  See the [Secrets guide](secrets#verify-a-connection-before-the-write).
- The `dokploy_web_server_backup` resource, which backs up the Dokploy host.
- Twenty data sources: `dokploy_mount`, `dokploy_port`, `dokploy_redirect`,
  `dokploy_security`, `dokploy_backup`, `dokploy_volume_backup`,
  `dokploy_schedule`, `dokploy_ai`, and the twelve
  `dokploy_<channel>_notification` data sources.

One new plan-time rule can reject a configuration. **A configuration that
sets both `replicas` and `swarm.mode` fails validation.** Dokploy uses the
mode and ignores `replicas`, so the pair never described a real setting. No
v1.7.0 configuration can fail because of this rule, because `swarm` is new.
Remove one of the two attributes when you add `swarm.mode`.

`dokploy_compose` has no `swarm` block, because Dokploy stores no Swarm
columns for a compose service. `dokploy_libsql` does not accept
`swarm.ulimits`, because Dokploy has no such column for LibSQL.

The provider now targets Dokploy v0.30.8. The endpoint census of v0.30.8 is
identical to that of v0.30.7.

## Upgrade to v1.0

v1.0.0 has no configuration change. Every attribute from v0.13.0 keeps its
shape, and a v0.13.0 state loads with an empty plan. The acceptance suite
proves it on `dokploy_project` and `dokploy_application`: v0.13.0 from the
registry creates the record, and the v1.0.0 build plans no change.

1. Update the version constraint to `~> 1.0`.
2. Run `terraform init -upgrade`.
3. Run `terraform plan`. The plan must be empty.

From v1.0.0 the provider follows semantic versioning. A minor release adds
resources, data sources, and attributes; a breaking change needs a major
release and a section in this guide. The Stability section of the
[provider index](../) states the rules.

## Upgrade to v0.13

v0.13.0 has no breaking change. Every attribute from v0.12.0 keeps its shape,
and the existing state loads with an empty plan.

1. Update the version constraint to `~> 0.13`.
2. Run `terraform init -upgrade`.
3. Run `terraform plan`. The plan must be empty.

v0.13.0 adds resources; nothing that exists changes. Two additions touch a
resource you may already use:

- `dokploy_application` and `dokploy_compose` accept three more source
  blocks: `gitlab`, `bitbucket`, and `gitea`. A configuration with the
  `github`, `git`, `docker`, or `raw` block keeps its behavior.
- `dokploy_environment_variables` writes the `env` text of an application, a
  compose, or an environment from a map. If you adopt it for a target that
  already sets `env`, remove `env` from the target and add
  `lifecycle { ignore_changes = [env] }` to it. The [Usage examples](usage-examples#environment-variables-as-a-map)
  guide shows the shape.

The new secret attributes have write-only companions, listed in the
[Secrets guide](secrets#write-only-companions).

## Upgrade to v0.12

v0.12.0 has no breaking change. Every attribute from v0.11.0 keeps its shape,
and the existing state loads with an empty plan.

1. Update the version constraint to `~> 0.12`.
2. Run `terraform init -upgrade`.
3. Run `terraform plan`. The plan must be empty.

v0.12.0 adds write-only companions to the secret attributes. The move to a
companion is optional. It is an in-place update, and it removes the secret
from the state. It needs Terraform 1.11 or later.

Old:

```hcl
resource "dokploy_postgres" "db" {
  name              = "db"
  environment_id    = dokploy_project.example.production_environment_id
  database_name     = "app"
  database_user     = "app"
  database_password = var.db_password
}
```

New:

```hcl
resource "dokploy_postgres" "db" {
  name                         = "db"
  environment_id               = dokploy_project.example.production_environment_id
  database_name                = "app"
  database_user                = "app"
  database_password_wo         = var.db_password
  database_password_wo_version = 1
}
```

The apply sends the value once and redeploys. After it, the state holds null
for `database_password`, and `terraform show` prints no password. To rotate
the password later, change the value and increase the version. See
[Secrets and sensitive values](secrets#write-only-companions) for the full
list of companions and the rules.

## Upgrade to v0.11

v0.11.0 is the last minor release with breaking changes before v1.0.0. It
renames one attribute, removes three, and adds one. The existing state loads
after the upgrade: `dokploy_backup` and `dokploy_compose` carry a state
upgrader. Your configuration needs the edits on this page.

## Before you upgrade

1. Run `terraform plan` with your current provider version. Make sure the
   plan is empty.
2. Update the version constraint:

   ```hcl
   terraform {
     required_providers {
       dokploy = {
         source  = "vanillauys/dokploy"
         version = "~> 0.11"
       }
     }
   }
   ```

3. Run `terraform init -upgrade`.
4. Apply the configuration edits below.
5. Run `terraform plan`. The plan must be empty.

## `dokploy_backup`: `schedule` is now `cron_expression`

The attribute takes the name that `dokploy_schedule` and
`dokploy_volume_backup` already use. The Dokploy API field is unchanged.

Old:

```hcl
resource "dokploy_backup" "db" {
  service_id     = dokploy_postgres.db.id
  service_type   = "postgres"
  database       = "app"
  prefix         = "backups/app/"
  schedule       = "0 3 * * *"
  destination_id = dokploy_destination.backups.id
}
```

New:

```hcl
resource "dokploy_backup" "db" {
  service_id      = dokploy_postgres.db.id
  service_type    = "postgres"
  database        = "app"
  prefix          = "backups/app/"
  cron_expression = "0 3 * * *"
  destination_id  = dokploy_destination.backups.id
}
```

What you must do: rename the attribute in each `dokploy_backup` block. A
configuration that still sets `schedule` fails at plan time with an
unsupported-argument error. The state upgrader moves the stored value to the
new name, so the plan after the rename is empty.

## `dokploy_libsql` data source: `database_password` is removed

The five other engine data sources never exposed the password. One
convention now covers all six. The `dokploy_libsql` resource still has the
attribute.

Old:

```hcl
data "dokploy_libsql" "db" {
  id = var.libsql_id
}

output "db_password" {
  value     = data.dokploy_libsql.db.database_password
  sensitive = true
}
```

New: read the password from the resource that manages the service, or store
it as an input variable. A configuration that references the attribute fails
at plan time with an unsupported-attribute error. A data source holds no
long-lived state, so no state upgrade is involved.

## `dokploy_compose`: `isolated_deployment` and `isolated_deployments_volume` are removed

Dokploy deprecated Isolated Deployment in v0.30.0. `service_networks`
replaces it: attach each compose service to the Docker networks it needs.

Old:

```hcl
resource "dokploy_compose" "stack" {
  name                        = "stack"
  environment_id              = dokploy_project.example.production_environment_id
  isolated_deployment         = true
  isolated_deployments_volume = true

  raw = {
    compose_file = file("${path.module}/docker-compose.yml")
  }
}
```

New:

```hcl
resource "dokploy_compose" "stack" {
  name           = "stack"
  environment_id = dokploy_project.example.production_environment_id

  raw = {
    compose_file = file("${path.module}/docker-compose.yml")
  }

  service_networks = [
    { service_name = "web", network_ids = [dokploy_network.internal.id] },
  ]
}
```

What you must do: remove the two attributes from each `dokploy_compose`
block. The state upgrader drops them from the stored state, so the plan
after the edit is empty. The provider no longer sends the two fields to
Dokploy, and Dokploy keeps the stored values. A stack that had Isolated
Deployment on keeps it on until you turn it off in the Dokploy UI.

## `dokploy_project`: use `production_environment_id`

This change is not breaking, but make it in the same upgrade. The examples
and guides used this expression to find the default environment:

```hcl
environment_id = [for e in dokploy_project.example.environments : e.id if e.name == "production"][0]
```

That expression forces a replacement of the service on every project update.
`environments` is a computed list, so a change to the project description
marks it unknown in the plan. The `for` expression becomes unknown too, and
an unknown `environment_id` forced a replacement of the service before v1.9.0.
A live check on Dokploy v0.30.5 planned a destroy and re-create of an
application after a description change.

New:

```hcl
environment_id = dokploy_project.example.production_environment_id
```

The new attribute selects the environment with the Dokploy `isDefault`
flag, not with the name, and it keeps its value in the plan of a project
update. The value is the same id, so the plan after the edit is empty.
Make this edit before the next change to a `dokploy_project` resource.

## After the upgrade

Run `terraform plan` once more. If the plan shows a replacement, stop and
compare the `environment_id` of the affected service with this page. If the
plan shows an unsupported argument or attribute, one of the edits above is
still missing.
