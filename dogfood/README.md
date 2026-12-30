# Dogfood harness

Read-only tooling that checks this provider against a **live** Dokploy
server. No script can modify the server: each script sends HTTP GET requests
only, and Dokploy exposes each mutation as POST.

| Script | Purpose |
|---|---|
| `introspect.py` | List the contents of a server: projects, environments, services, domains, and their child resources. The script reports each secret as a length and never prints the value. |
| `generate_imports.py` | Write Terraform `import` blocks for the live resources of a server. [What the generator leaves out](#what-the-generator-leaves-out) lists the exceptions. |
| `dry-run.sh` | Build the provider, import the live stack into a throwaway state, let Terraform generate the configuration, patch in each live secret value that Terraform refused to write, delete the `app_name` lines, and require an empty second plan. |

## Run the harness

```bash
export DOKPLOY_ENDPOINT=https://your-dokploy-host
export DOKPLOY_API_KEY=...
DOKPLOY_DOGFOOD=1 ./dogfood/dry-run.sh
```

`dry-run.sh` never runs `terraform apply`. On success, it deletes its scratch
directory. On failure, it keeps `dogfood/scratch/` so that you can inspect the
generated configuration:

- An empty `imports.tf` (no live resource of a supported type) is a hard
  failure. The script prints
  `FAIL: nothing to import (empty stack or generator bug)` and exits 1. It
  never continues to an empty, and therefore misleading, plan.
- A failure in the `terraform import` loop also keeps `dogfood/scratch/`. A
  stale id from acceptance-test debris that no longer exists on the server is
  one example. The cleanup is one explicit call at the single PASS exit of the
  script, not an `EXIT` trap. No failure path deletes `$SCRATCH`, so the
  scratch state, the imports that succeeded, and `generated.tf` stay on disk
  for inspection.

The harness is **not** part of CI. It needs a real server, and CI only has a
disposable one.

## What the generator leaves out

`generate_imports.py` writes a comment in `imports.tf` for these records:

- **The data volume of a database engine.** See
  [Database engines own a mount that nobody asked for](#database-engines-own-a-mount-that-nobody-asked-for).
- **A vault provider.** The server redacts the config block. Import the record
  by hand and supply the block for its type.
- **A user.** Dokploy never returns a password. Import the user by hand and add
  `password` or `password_wo`. The script imports the permissions of the user.
- **A GitHub App.** Only the `dokploy_github_provider` data source exists.
- **An Azure DevOps provider and a telemetry provider.** Dokploy never returns
  their secrets. Import the record by hand and supply them.
- **An application or a compose service without a complete source.**
  `dokploy_application` and `dokploy_compose` require exactly one source block.
  The script also skips the child records of that service.

The script writes nothing for these resources:

- `dokploy_preview_deployment`. Dokploy also creates a preview deployment for
  each pull request, and such a record does not belong in a configuration.
- `dokploy_environment_variables`. The import of the target already carries its
  `env`.
- `dokploy_api_key`. It has no import.

## Database engines: the sensitive gap in `-generate-config-out`, and its fix

`terraform plan -generate-config-out` cannot, on its own, produce a
configuration that later plans cleanly for a stack with a database engine
resource. This applies to `dokploy_postgres`, `dokploy_mysql`,
`dokploy_mariadb`, `dokploy_mongo`, `dokploy_redis`, and `dokploy_libsql`. The
command exits nonzero, but it still writes `generated.tf` first:

```
Error: Invalid Attribute Combination
  with dokploy_mysql.<label>, on generated.tf line N:
  No attribute specified when one (and only one) of [database_password] is
  required
```

Root cause: `database_password` is `Sensitive`, and a validator of the provider
demands exactly one of `database_password` and `database_password_wo`. The
server requires a password from the caller and never generates one. The
configuration generator of Terraform refuses to write a value for a `Sensitive`
attribute and writes `null # sensitive` instead. The validator then rejects the
configuration. The `database_root_password` of MySQL and MariaDB is also
`Sensitive`, but it is `Optional` and `Computed`. It gets the same
`null # sensitive` treatment, but it does not cause an error.

This is not a bug in the read path of the provider. If you write the real
`database_password` into `generated.tf` by hand and continue the import and
the second plan, each resource in the stack converges to `No changes`. The gap
is in `-generate-config-out` alone.

**The fix:** `dry-run.sh` tolerates the nonzero exit of that one command and
verifies that `generated.tf` exists. It then runs
`generate_imports.py --patch-sensitive` on the file before the import loop.
That function finds each `<attr> = null # sensitive` marker that the generator
leaves behind. It matches the pattern and never a hardcoded attribute name.
Two records need a different key: the credentials of a compose backup are in its
`metadata`, and the secrets of the preview block have the prefix `preview`.
For each marker, it reads the real value from the same live, read-only `.one`
endpoint that the harness already calls, and writes the value into the
configuration in place. The import loop and the final `-detailed-exitcode`
plan run unchanged after that.

The patch strengthens the round-trip assertion. With the real password in the
configuration, the final `No changes` result is only possible when Read
returns that exact string. A deliberately wrong value in the same place
produces a reported diff.

**The patch cannot restore a secret that Dokploy does not return.** Dokploy
v0.31.0 and later masks the `api_key` of `dokploy_ai`, and v0.31.6 and later
omits the `password` of `dokploy_registry`. The round trip of a server with one
of these records cannot pass.

**The same pass deletes each `app_name` line of a service.** Terraform writes
the live value into `generated.tf`, because the attribute is `Optional`. Only
Dokploy can set the name, so the provider rejects a configured value.

**The patch does not add a new exposure of secrets.** The only secrets
guarantee in this repository is the one in the table above: `introspect.py`
never prints a secret value. That guarantee does not cover `dry-run.sh` or
files on disk. `dry-run.sh` already writes `$SCRATCH/terraform.tfstate`, and
the Terraform state stores attribute values in cleartext by design. The script
keeps that file on each failure path. `.gitignore` excludes `dogfood/scratch/`
and `*.tfstate` for this reason. The patched `generated.tf` holds the same
secret, in the same directory, with the same lifecycle as the state file.

**Verification scope:** a fixture stack with all six engines went through this
mechanism end to end (Dokploy v0.32.1, 2026-12-31).

## Verified: `--patch-sensitive` also covers optional sensitive attributes

A sensitive attribute has one of two shapes. The provider demands a value for
some, and accepts null for others:

| Attribute | Null in the configuration | `-generate-config-out` behavior |
|---|---|---|
| `database_password`, `dokploy_security.password` | Rejected | `null # sensitive`, then the validator of the provider rejects the configuration |
| `dokploy_application.build_secrets`, `dokploy_destination.access_key` / `secret_access_key` | Accepted | `null # sensitive`, then the plan shows a diff against the live value |

The second case fails differently: no error, only a plan that never
converges. The patcher matches the `<attr> = null # sensitive` pattern and not
the shape of the attribute, so it handles both. A full round trip over a fixture
with a live `build_secrets` value reached `No changes`, with 12 patched
sensitive attributes in that run. An unpatched `build_secrets` shows a diff
there, so the empty plan is the proof, not the absence of an error.

## Database engines own a mount that nobody asked for

When you create a `dokploy_postgres`, `dokploy_mysql`, `dokploy_mariadb`,
`dokploy_mongo`, `dokploy_redis`, or `dokploy_libsql`, Dokploy attaches a
volume mount for the data directory of the container at once. A live check on
the rig (Dokploy v0.29.13, 2026-07-28) showed that a new postgres already owns
the `volumeName` `"<appName>-data"` at `/var/lib/postgresql/18/docker`, and
nothing requested it. A libsql service does the same (verified on v0.30.5,
2026-09-04): `"<appName>-data"` at `/var/lib/sqld`.

It is an ordinary mount, and `mounts.remove` deletes it. It belongs to the
server, not to a configuration. Two rules follow:

- **`generate_imports.py` skips it**, and marks the skip with a
  `# skipped <id>: ...` comment in `imports.tf` instead of a silent omission.
  An import of that mount puts a `dokploy_mount` in charge of a volume that
  the engine resource recreates on its own, and a `terraform destroy` of that
  resource deletes the data directory of the database.
- **The rule is checked, not guessed**: `type == "volume"` *and*
  `volumeName == appName + "-data"`. The script still imports a user volume
  whose name only ends in `-data`. `introspect.py` labels the same mounts with
  the same rule.

## The backup plane has three discovery paths

A live check (Dokploy v0.29.13, 2026-07-28) showed three discovery paths.
`generate_imports.py` needs all three. A read of the parent record alone
misses two of them.

| Resource | Discovery path |
|---|---|
| `dokploy_backup` | The embedded `backups` array of the parent. There is no `backup.all`, and `backup.create` returns a literal null, so this array is the only place that lists a backup id. |
| `dokploy_schedule` | `schedule.list`, which requires `id` **and** `scheduleType`. The `schedules` key of the parent reads null even when schedules exist. |
| `dokploy_volume_backup` | `volumeBackups.list`, which requires `id` **and** `volumeBackupType`. The `volumeBackups` key of the parent also reads null. |

The two list endpoints validate their type against **different enums**. A
query with a type that the endpoint does not accept returns HTTP 400, not an
empty list. The generator guards on each enum. Volume backups attach to any
service with a volume, Redis included. Schedules attach to `application`,
`compose`, `server`, and `dokploy-server`, and since Dokploy v0.32.1 to a
database. An older server returns HTTP 400 for a database, and the generator
then writes no schedule.
