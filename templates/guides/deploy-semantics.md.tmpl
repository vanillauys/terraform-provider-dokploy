---
page_title: "Deploy semantics"
subcategory: ""
description: |-
  How deploy_on_change and deployment_timeout work, what starts a deploy, and how a deploy fails.
---

# Deploy semantics

Each service resource in this provider carries two attributes that exist only
in Terraform, never on the Dokploy server. The service resources are the
applications, the compose services, and the six database engines.

- `deploy_on_change` (boolean, default `true`): deploy after a create, and
  after a change to an attribute that starts a deploy.
- `deployment_timeout` (string, default `"15m"`): the maximum wait for a
  deploy to reach a terminal status, as a Go duration string.

Because these attributes are provider-only, `terraform import` cannot recover
them. See
[What import cannot do](adopting-an-existing-instance#what-import-cannot-do).

`dokploy_preview_deployment` has only `deployment_timeout`. It deploys once,
when Terraform creates it.

## What starts a deploy

With `deploy_on_change = true`, each create deploys the service. After that,
the resource decides which change deploys:

| Resource | A change that starts a deploy |
|----------|-------------------------------|
| `dokploy_application` | The source block, `build`, `env`, `build_args`, `build_secrets`, `create_env_file`, `watch_paths`, `enable_submodules`, `network_ids`, `detach_dokploy_network`, `replicas`, `command`, `args`, the CPU and memory settings, `registry_id`, `build_server_id`, `build_registry_id`, and `swarm` |
| `dokploy_postgres`, `dokploy_mysql`, `dokploy_mariadb`, `dokploy_mongo`, `dokploy_redis` | `docker_image`, the passwords and their `_wo_version`, `env`, `external_port`, `network_ids`, `detach_dokploy_network`, `command`, `args`, the CPU and memory settings, `replicas`, `replica_sets` (MongoDB), and `swarm` |
| `dokploy_compose` | Each attribute except `name`, `description`, `icon`, `assigned_to`, `deploy_on_change`, `deployment_timeout`, `fresh_volumes`, and `delete_volumes` |
| `dokploy_libsql` | Each attribute except `name`, `description`, `assigned_to`, `deploy_on_change`, and `deployment_timeout` |

Three results of these rules are easy to miss:

- **A change of `trigger_type` or `trigger_tags` deploys at once.** These
  attributes select the git events that start an auto-deploy. On
  `dokploy_application`, they are part of the `github` block, and
  `dokploy_compose` deploys on almost every change.
- **A change of `environment_id` also deploys a `dokploy_compose` or a
  `dokploy_libsql`.** It does not deploy the other services.
- **A change of `dokploy_environment_variables` or `dokploy_patch` never
  deploys.** Dokploy applies it on the next deploy of the service.

## What happens on a deploy

The provider starts the deploy, then polls until the deploy reaches a terminal
status, `deployment_timeout` expires, or Terraform cancels the operation.

- **A failed deploy fails the apply.** The diagnostic shows the Dokploy status.
  For an application or a compose service, it also shows the deployment
  identifier. After a failed create, Terraform marks the resource as tainted,
  and the next apply replaces it.
- **A timeout also fails the apply**, but the deploy continues on the server.
  Terraform stops the wait. Dokploy does not stop the work.

An apply that appears to hang is almost always a deploy in progress.

## Database deploys fail when the container never starts

Since Dokploy v0.30.5, a database deploy waits until each replica of the
service reaches the `running` state. If that takes more than 45 seconds, the
deploy call fails with a `did not converge` error. The service status becomes
`error`, and the apply fails. `deployment_timeout` does not change this limit.
Before v0.30.5, the same deploy reported success as soon as the service
existed. This applies to all six database engines. Application and compose
deploys are not affected.

## Disable the deploy

Set `deploy_on_change = false` to store a configuration without a deploy. The
provider writes the change to Dokploy. The change takes effect on the next
deploy that you start by other means, for example in the Dokploy UI.

A change of `deploy_on_change` alone starts no deploy. If you set it back to
`true`, the provider does not deploy the changes that it stored before.

**A change of an external port of a database always deploys.** Dokploy
deploys the service itself when it stores the port, so
`deploy_on_change = false` does not stop that deploy. The same is true for a
create with an external port.

## A new database password

**For PostgreSQL, MySQL, MariaDB, and MongoDB, a change of `database_password`
sets the new password in the running database.** The provider does this before
the deploy, so the change also takes effect with `deploy_on_change = false`.
The old password stops at once: update each client of the database in the same
apply. The same applies to the `database_root_password` of MySQL and MariaDB.

The database must run. If it still starts, for example some seconds after a
deploy, the provider tries again for a maximum of one minute. If Dokploy finds
no running container, the provider stores the password in Dokploy only, and it
shows a warning:

- A database that never started uses the new password at its first start.
- A database that already has data keeps its old password, because these images
  read the password only when they start with an empty data directory. Set the
  new password in the database yourself.

If the apply fails with `Changing the ... password`, the database keeps its old
password. There are two usual causes:

- The database needs more than one minute to start. Apply again when it runs.
- The password in Dokploy is not the real password. This is the result of a
  password change with provider v1.17.0 or earlier. Set the password that
  Dokploy stores in the database yourself, and apply again.

`dokploy_redis` and `dokploy_libsql` read the password at each start, so a new
password takes effect on the next deploy. With `deploy_on_change = false`, the
provider stores the password, and the change waits for a deploy that you start.

If you leave the root password of MySQL or MariaDB unset, the server generates
one.

## Swarm changes need a deploy

The `swarm` attribute of `dokploy_application` and of the six database
resources writes to Dokploy on apply, but the Dokploy update endpoints do not
deploy. A swarm change reaches the running service at the next deploy.

A swarm change counts as a deploy trigger. With `deploy_on_change = true`, the
default, the change starts the deploy that applies it.

Set `replicas` or `swarm.mode`, not both. The provider rejects the pair at
plan time, because Dokploy uses the mode and ignores `replicas`. Swarm cannot
change the mode of a service that exists. `dokploy_compose` has no `swarm`
block.

## Two engines whose default image does not exist

The server-side default `docker_image` for MariaDB and MongoDB does not exist
on Docker Hub. The defaults are `mariadb:6` and `mongo:15`, and Dokploy
v0.32.3 still uses them.

If you leave `docker_image` unset on [`dokploy_mariadb`](../resources/mariadb)
or [`dokploy_mongo`](../resources/mongo), each deploy fails with a Docker
manifest-unknown error. With the default `deploy_on_change = true`, the first
apply fails. Set an explicit tag that exists:

```hcl
resource "dokploy_mariadb" "db" {
  name              = "app-db"
  environment_id    = dokploy_project.example.production_environment_id
  database_name     = "app"
  database_user     = "app"
  database_password = var.db_password
  docker_image      = "mariadb:11.4"
}
```

For `dokploy_mongo`, `mongo:7` is a valid equivalent. The other four engines
have usable server defaults. Pin an explicit tag for all six engines.

## Compose: `command` replaces the deploy command

`dokploy_compose.command` does not extend the deploy command of Dokploy. It
**replaces** it. Dokploy runs your command instead of `docker compose up` or
`docker stack deploy`. Dokploy adds `docker` in front of the command, so start
it with the subcommand, for example
`compose -p <app_name> -f ./docker-compose.yml up -d`. Without `-p`, Docker uses
the directory name as the project name, and Dokploy does not find the
containers. If the command does not deploy the stack itself, each deploy fails.

Leave `command` unset unless you must replace the deploy command.

## What this provider does not expose

Imperative operations are not Terraform resources. `application.deploy`,
`compose.deploy`, `rollback`, `compose.import`, `compose.randomizeCompose`, and
the `manualBackup*` family are available through the Dokploy API and the UI.
The provider does not model them. A Terraform resource describes a desired
state, and a deploy is an event.

The deploy that this provider does start is a consequence of a state change.
That is why `deploy_on_change` controls it, not a resource of its own.

One option of a compose deploy is an attribute. With `fresh_volumes = true`,
each deploy that the provider starts first removes the volumes of the stack.
**The data in the volumes is lost.** The default is `false`. Dokploy ignores
the option for `compose_type = "stack"`.
