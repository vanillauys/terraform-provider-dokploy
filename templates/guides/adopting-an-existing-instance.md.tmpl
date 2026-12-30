---
page_title: "Adopt an existing Dokploy server"
subcategory: ""
description: |-
  Import a running Dokploy server into the Terraform state without a rebuild.
---

# Adopt an existing Dokploy server

Most users reach this provider with a Dokploy server that already runs. This
guide brings that server under Terraform management through **import**. It
never recreates a service.

## Decide what Terraform owns

Before you import anything, decide for each service whether Terraform or the
Dokploy UI owns it. This is not a style choice.

`dokploy_application` and `dokploy_compose` **own the whole service**. An
apply of either resource rewrites the source, build, and environment
configuration of the service. The next apply therefore replaces each setting
that changed in the Dokploy UI. Manage an application or a compose service in
Terraform or in the UI, not in both.

Most attributes that you omit go back to their defaults. For example, an
omitted `env`, `build_secrets`, or `watch_paths` clears the value from the
Dokploy UI. Read the first plan after an import with care: it shows each value
that the apply changes.

## Database engines own their data mount

A `dokploy_postgres` (or `dokploy_mysql`, `dokploy_mariadb`, `dokploy_mongo`,
`dokploy_redis`, `dokploy_libsql`) creates a volume mount for its data
directory at create time, and owns it from then on. That mount belongs to the
engine resource. Do not give Terraform a second claim on it:

- **Do not import it** as a [`dokploy_mount`](../resources/mount). The script
  `generate_imports.py` (see below) skips it, but a hand-written `import` block
  does not.
- **Do not declare one in a new configuration.** The same rule applies to a
  stack that you write from scratch. A `dokploy_mount` on the data directory
  of a database gives Terraform a volume that the engine resource recreates on
  its own. A `terraform destroy` of that mount deletes the data directory of
  the database.

Use `dokploy_mount` on a database engine only for other volumes:
configuration files, seed scripts, or an extra data directory that you manage.
Never use it for the data directory of the engine.

## Import one service

Write an `import` block with the id of the service. The page of a service in
the Dokploy UI shows the id in its URL, as the `service` parameter.

```hcl
import {
  to = dokploy_postgres.db
  id = "<postgres-id>"
}
```

Each resource page shows the id that the resource needs. Then write the
resource block by hand, or let Terraform 1.5 or later generate it:

```bash
terraform plan -generate-config-out=generated.tf
```

## Correct the generated configuration

`terraform plan -generate-config-out` writes the file and then fails for most
services. The file needs two corrections:

1. **Delete each `app_name` line.** Dokploy generates this value, and the
   provider rejects a configuration that sets it. This applies to
   `dokploy_application`, `dokploy_compose`, and each database resource except
   `dokploy_libsql`. The error is `Dokploy generates app_name`.
2. **Replace each `null # sensitive` that has a value on the server.** Terraform
   does not write a sensitive value into the file. For a database, set
   `database_password` to the current password. Without it, the error is:

   ```
   Error: Invalid Attribute Combination

   No attribute specified when one (and only one) of [database_password] is
   required
   ```

   An optional attribute, such as `build_secrets`, gives no error. The plan
   then shows that the apply clears the value.

Run `terraform plan` again. With the correct values, the plan has only the
imports. Then run `terraform apply`.

To keep the password out of the state, set `database_password_wo` and
`database_password_wo_version` instead. The first apply then sends the password
again and deploys the database. Import with the plain attribute first if the
database must not restart at that time.

## List all services with the scripts

The [provider repository](https://github.com/vanillauys/terraform-provider-dokploy)
has a read-only harness in `dogfood/`. Clone the repository to use it.
`introspect.py` and `generate_imports.py` need Python 3 and send HTTP GET
requests only. Dokploy exposes each mutation as POST, so the scripts cannot
modify the server. They send only the API key, so they do not work through a
proxy that needs more headers.

```bash
export DOKPLOY_ENDPOINT=https://dokploy.example.com
export DOKPLOY_API_KEY=...

./dogfood/introspect.py
./dogfood/generate_imports.py > imports.tf
```

`introspect.py` lists projects, environments, services, domains, and their
child resources. It reports each password and each `env` as a length and never
prints the value.

`generate_imports.py` writes an `import` block for each record that it
supports. Copy `imports.tf` into your configuration, and continue with
[Correct the generated configuration](#correct-the-generated-configuration).

The script writes a comment instead of a block for these records:

- The data mount of each database engine.
- Each vault provider and each user. Dokploy does not return their secrets, so
  import them by hand.
- Each GitHub App, which has only a data source.
- A compose service without a complete source, or with a GitLab, Bitbucket,
  Gitea, or Azure DevOps source. `dokploy_compose` supports these four sources,
  so import such a service by hand.

The script does not mention these records at all. Import them by hand:

- Schedules of a database, a remote server, or the Dokploy host.
- Azure DevOps providers, telemetry providers, tags, patches, and preview
  deployments.
- The settings and the backup of the Dokploy host, and the sign-in requirement
  of an organization.

An API key cannot be imported, because Dokploy returns the key only once.

### Import the backup of the Dokploy host

`dokploy_web_server_backup` takes the id of the backup:

```bash
terraform import dokploy_web_server_backup.nightly <backup-id>
```

Set `include_encryption_key`, `enabled`, and `keep_latest_count` in the
configuration to match the record, and run a plan: the plan must be empty.

## Test the import without an effect on your state

`dogfood/dry-run.sh` runs the full procedure in a throwaway state. It builds
the provider from the repository, so it also needs Go and Terraform:

```bash
DOKPLOY_DOGFOOD=1 ./dogfood/dry-run.sh
```

The script imports the resources, generates the configuration, writes the live
value of each sensitive attribute into it, and requires an empty second plan.
It never runs `terraform apply`. On success, it deletes `dogfood/scratch/`. On
failure, it keeps the directory for inspection. The state and the
configuration in it hold secrets in cleartext, so delete the directory after
the inspection.

The script does not delete the `app_name` lines. For a server with services,
it therefore stops at the second plan with `Dokploy generates app_name`.
Delete these lines from `dogfood/scratch/generated.tf`, and run the plan again:

```bash
export TF_CLI_CONFIG_FILE="$PWD/dogfood/scratch/.terraformrc"
terraform -chdir=dogfood/scratch plan
```

## Reference a record without an import

A second Terraform workspace often needs only a reference to a record that
the first workspace owns. Use a data source for this case. A data source
reads the record and never changes it, so no import and no second owner are
needed.

- **Children of a service:** `dokploy_mount`, `dokploy_port`,
  `dokploy_redirect`, `dokploy_security`, `dokploy_backup`,
  `dokploy_volume_backup`, `dokploy_schedule`, and `dokploy_patch`. A lookup
  takes an `id`, or the id of the parent and the attributes that identify the
  child.
- **Other records:** projects, environments, services, domains, destinations,
  registries, servers, notifications, and more. Most lookups take an `id` or a
  `name`.

The data sources do not return passwords, access keys, or private keys, with
one exception: `database_root_password` of `dokploy_mysql` and
`dokploy_mariadb`. The `env` of a project, an environment, or a service and the
`refresh_token` of an application or a compose service are also in the state of
the reader. The
[usage example](usage-examples#look-up-existing-records) shows three lookups.

## What import cannot do

**Provider-only attributes do not survive an import.** `deploy_on_change` and
`deployment_timeout` exist only in Terraform. An import sets them to their
defaults, `true` and `"15m"`. If the configuration of an imported resource sets
a different value, the first plan shows that change, and the first apply
settles it without a deploy.

`dokploy_compose` has two more: `fresh_volumes` becomes `false`, and
`delete_volumes` becomes `true`. **With `delete_volumes = true`, a destroy also
deletes the volumes of the stack.** Set it to `false` and apply before you
remove an adopted service from Terraform.

**Some secrets do not come back from Dokploy.** An import leaves them null:
the config block of `dokploy_vault_provider`, `password` of `dokploy_registry`
and `dokploy_user`, `api_key` of `dokploy_ai`, `personal_access_token` of
`dokploy_azure_devops_provider`, and the endpoint and keys of
`dokploy_telemetry_provider`. Set the value in the configuration. The first
apply writes it. `dokploy_user` is different: a password replaces the account,
so add `lifecycle { ignore_changes = [password] }` first.

**The Dokploy API cannot delete the default `production` environment.** A
`terraform destroy` of an imported `production` environment therefore fails by
design. Remove it from the state instead:

```bash
terraform state rm dokploy_environment.production
```

## After adoption

Run a plan and make sure that it is empty. A plan that stays empty across
later applies shows that the adoption succeeded.

[Deploy semantics](deploy-semantics) describes what starts a deploy after
Terraform owns a service.
