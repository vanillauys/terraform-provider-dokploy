---
page_title: "Changelog"
subcategory: ""
description: |-
  Every release of the provider, newest first. Generated from CHANGELOG.md.
---

# Changelog

All notable changes to this project will be documented in this file.
The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.19.1] - 2027-01-02

### Fixed

- A password change of `dokploy_postgres`, `dokploy_mysql`, `dokploy_mariadb`,
  or `dokploy_mongo` no longer fails, and no longer stores the password in
  Dokploy only, while the database starts. This occurred for some seconds after
  a deploy. The provider now tries again for a maximum of one minute.

## [1.19.0] - 2027-01-02

### Added

- `swarm.health_check.start_interval` on `dokploy_application` and the six
  database resources: the time between two checks during `start_period`. It
  needs Dokploy v0.32.3 or later.
- `icon` on `dokploy_project` and its data source: an `https://` link to the
  icon that the Dokploy UI shows. It needs Dokploy v0.32.2 or later.

### Changed

- The stated compatibility pin moves from Dokploy v0.32.1 to v0.32.3. The
  census of a fresh v0.32.3 rig is in `internal/client/doc.go`
  "v0.32.3 census".
- The `icon` description of `dokploy_application` and `dokploy_compose` no
  longer names an icon name as a valid value. Dokploy v0.32.2 or later rejects
  it with HTTP 400.

## [1.18.0] - 2026-12-31

### Added

- `github.trigger_tags` on `dokploy_application`, and `trigger_tags` on
  `dokploy_compose` and its data source: glob patterns for the tag names that
  start an auto-deploy when `trigger_type` is `tag`. It needs Dokploy v0.32.1
  or later.
- `dokploy_schedule` runs a job in a database container: `schedule_type` also
  takes `postgres`, `mysql`, `mariadb`, `mongo`, `redis`, and `libsql`, and
  the data source finds such a job. `shell_type` defaults to `sh` for a
  database. It needs Dokploy v0.32.1 or later.
- `onepassword` on `dokploy_vault_provider`: read runtime secrets from a
  1Password Environment through a service account. It needs Dokploy v0.32.1 or
  later.

### Changed

- The stated compatibility pin moves from Dokploy v0.32.0 to v0.32.1. The
  census of a fresh v0.32.1 rig is in `internal/client/doc.go`
  "v0.32.1 census".
- The README, the guides, and the resource pages agree with the provider code
  and with Dokploy v0.32.1. The corrections with an effect on a configuration:
  - `certificate_type = "custom"` on `dokploy_domain` selects a Traefik
    certificate resolver. For an uploaded `dokploy_certificate`, use `none`.
  - `regex` on `dokploy_redirect` matches the full URL, not only the path.
  - An application or a database attaches only to an `overlay` network.
  - A `dokploy_vault_provider` with `assignments = []` serves no project.
- The README and the secrets guide show how to read secrets from a secret
  manager, with 1Password as the example.
- `command` on `dokploy_schedule` is optional for the targets `server` and
  `dokploy-server`, which run `script`.
- With `deploy_on_change`, a change of `name`, `description`, `icon`, or
  `assigned_to` on `dokploy_compose` or `dokploy_libsql` no longer deploys the
  service.
- The plan rejects these configurations, which applied and then failed on each
  run:
  - `dokploy_backup` with `service_type = "compose"` and no `service_name`, or
    with `compose_database_type = "libsql"`.
  - `dokploy_volume_backup` with `turn_off = true` for a database, or for a
    compose service and no `service_name`.
  - `dokploy_schedule` for a service and no `command`, for a compose service
    and no `service_name`, or for a host and no `script`.
  - `dokploy_application` with the build type `railpack` and no
    `railpack_version`.

### Fixed

- A change of `database_password` on `dokploy_postgres`, `dokploy_mysql`,
  `dokploy_mariadb`, and `dokploy_mongo` now sets the new password in the
  running database. Before, the provider stored it in Dokploy and deployed,
  but a database with data kept its old password. The same applies to
  `database_root_password` on MySQL and MariaDB. If the database does not run,
  the provider stores the password only and shows a warning. If an earlier
  release changed the password, see "A new database password" in the
  "Deploy semantics" guide.
- `verify_connection` on `dokploy_bitbucket_provider` tests the configured
  workspace or username. Before, the test always failed. With `email`, it needs
  `workspace_name` or `username`.
- `dokploy_bitbucket_provider` accepts a `username` together with `email` and
  an API token, as the Dokploy UI stores it. Before, the provider rejected the
  configuration of an imported connection.
- `builds_concurrency` on `dokploy_server` rejects a value above 100 in the
  plan. Before, the apply failed.
- With `deploy_on_change`, a change of `replicas`, `command`, `args`, a CPU or
  memory setting, `registry_id`, `build_server_id`, or `build_registry_id` on
  `dokploy_application` now deploys the application. Before, the running
  service kept the old value until the next deploy.
- A failed update no longer loses the move of a secret to its write-only
  attribute. Before, if you set `password_wo` without `password_wo_version`
  and the update failed, the next plan showed no changes, and Dokploy kept
  the old secret. This applied to each resource with a write-only secret that
  Dokploy can change in place.
- An update of `dokploy_application` or `dokploy_compose` with
  `deploy_on_change` always waits for its own deploy. Before, if the deploy
  started between two reads of one status check, the provider took the result
  of the previous deploy. The apply then ended too early, and a failed deploy
  could look like a success.
- `accessed_servers` and `accessed_git_providers` on `dokploy_user_permissions`
  fail with an error that names the enterprise license. Before, Terraform
  reported an inconsistent result.
- The import scripts in `dogfood/` cover all source types, schedules on each
  target, tags, patches, and the settings and backups of the Dokploy host.

## [1.17.0] - 2026-12-28

### Added

- `headers` on the provider, with the `DOKPLOY_HEADERS` environment variable
  as the fallback: HTTP headers that the provider adds to every request, for
  a server behind a proxy such as Cloudflare Access. The map is sensitive,
  and a redirect to another host does not get the headers
  ([#175](https://github.com/vanillauys/terraform-provider-dokploy/issues/175)).

## [1.16.0] - 2026-12-25

### Added

- `dokploy_preview_deployment`: a copy of an application that runs one branch
  or one image tag on its own domain, with the `url` as an output. It needs
  Dokploy v0.32.0 or later.
- `project_ids` on the twelve notification resources and data sources: limit
  the deploy, build error, database backup, and volume backup messages of a
  channel to some projects. Dokploy drops an unknown id without an error when
  the set also has a known one, so the provider reports each dropped id. It
  needs Dokploy v0.32.0 or later.
- `access` on `dokploy_api_key`: a `readOnly` key, or a `custom` key with a
  list of capabilities, for all or for some projects, environments, and
  services. An older server ignores the limits and creates a key with full
  access, so the provider reads the key back, deletes it, and fails. It needs
  Dokploy v0.32.0 or later.
- `preview_deployments.isolated_volumes` on `dokploy_application`: give each
  preview its own empty volumes, or let the previews share the data of the
  application. It needs Dokploy v0.32.0 or later.
- `mcp_enabled` on `dokploy_web_server_settings`: serve the Dokploy MCP
  server on the dashboard domain. It needs an HTTPS domain and Dokploy
  v0.32.0 or later.
- `verify_connection` on `dokploy_server`: test the SSH connection after the
  write. It needs Dokploy v0.32.0 or later.

### Deprecated

- `auto_renew` on `dokploy_certificate`, `description` on `dokploy_server` and
  `dokploy_schedule`, `title` and `subtitle` on `dokploy_application`, the same
  attributes on the data sources, and `is_registered` on the `dokploy_user`
  data source. Dokploy v0.32.0 removed the fields. v2.0.0 removes the
  attributes.

### Fixed

- Dokploy v0.32.0 removed the columns behind `description` on
  `dokploy_server` and `dokploy_schedule`, `title` and `subtitle` on
  `dokploy_application`, and `auto_renew` on `dokploy_certificate`. With
  provider v1.15.0, a create or an update that set one of them failed with
  "Provider produced inconsistent result after apply". The provider now keeps
  the configured value in the Terraform state. The value has no effect on
  Dokploy v0.32.0 or later.
- `dokploy_certificate` with `auto_renew = true` no longer replaces the
  certificate on every plan against Dokploy v0.32.0. A change of `auto_renew`
  is now an in-place change of the state.
- `is_registered` on the `dokploy_user` data source and `auto_renew` on the
  `dokploy_certificate` data source are null on Dokploy v0.32.0 or later,
  which removed both. They read `false` before.

### Changed

- `dokploy_gitlab_provider` and `dokploy_bitbucket_provider` read the user id
  of the API key from an endpoint that also accepts a key with `access`.
- The stated compatibility pin moves from Dokploy v0.31.13 to v0.32.0. The
  census of a fresh v0.32.0 rig is in `internal/client/doc.go`
  "v0.32.0 census". Resource limit profiles, custom roles, and the audit log
  (enterprise license) are not modeled.
- The descriptions of the cron attributes state that Dokploy v0.32.0 or later
  rejects an invalid cron expression, and that it accepts 5 fields, 6 fields,
  or an alias such as `@daily`.

## [1.15.0] - 2026-12-21

### Added

- `dokploy_azure_devops_provider` resource and data source: an Azure DevOps
  connection (Git > Azure DevOps) that authenticates with a personal access
  token, with a `personal_access_token_wo` companion. Dokploy never returns
  the token, so the provider keeps it from the configuration. It needs
  Dokploy v0.31.13 or later.
- The `azure_devops` source block on `dokploy_application` and
  `dokploy_compose`: deploy from a repository of an Azure DevOps project. It
  needs Dokploy v0.31.13 or later.
- `s3_env_auth` on `dokploy_web_server_settings`: let the backups on the
  Dokploy host use its IAM role or environment credentials for a destination
  without keys. Only the instance owner can change it. It needs Dokploy
  v0.31.13 or later.

### Changed

- `dokploy_destination` accepts a configuration without `access_key` and
  `secret_access_key` (and their write-only companions). Such a destination
  uses the IAM role or the environment credentials of the machine that runs
  the backup. Set both keys or neither. If you remove both keys from the
  configuration, the provider clears them on the server. It needs Dokploy
  v0.31.13 or later.
- The stated compatibility pin moves from Dokploy v0.31.12 to v0.31.13. The
  census of a fresh v0.31.13 rig is in `internal/client/doc.go`
  "v0.31.13 census". The monitoring agent of v0.31.13 and the repository
  exclusions (enterprise license) are not modeled.

## [1.14.0] - 2026-12-15

### Added

- `assigned_to` on `dokploy_project`, `dokploy_environment`,
  `dokploy_application`, `dokploy_compose`, `dokploy_libsql`, and the five
  database resources, and on the data sources of the same names: the ID of
  the Dokploy user that the item is assigned to. Dokploy assigns a new item
  to the user of the API key. Set the attribute to assign the item to
  another member. The provider then calls `project.reassign`, so the API key
  must belong to an owner or an admin. A reassignment of a project also
  moves each environment and service in it that had the same assignee. If
  you remove the attribute, the item keeps its assignee, because Dokploy has
  no call that clears an assignment. It needs Dokploy v0.31.9 or later.
- `service_networks.attach_dokploy_network` on `dokploy_compose`: attach a
  compose service without a domain to the shared `dokploy-network`, so that
  other Dokploy services can reach it. The only value is `true`. It needs
  Dokploy v0.31.9 or later.
- `dokploy_organization_sign_in_requirement`: the sign-in method that the
  API key's active organization requires of its members (`none`,
  `two_factor`, or `passkey`). The user of the API key must be the owner
  and must already meet the requirement, so an API key can set `none` and
  `two_factor` only. `terraform destroy` sets the requirement back to
  `none`. It needs Dokploy v0.31.11 or later.
- `sign_in_requirement` (read-only) on `dokploy_organization` and its data
  source.

### Changed

- `service_networks.network_ids` on `dokploy_compose` is optional, so that
  an entry can set only `attach_dokploy_network` or
  `detach_dokploy_network`.
- The stated compatibility pin moves from Dokploy v0.31.8 to v0.31.12. The
  endpoint census of a fresh v0.31.9 install (2026-12-09) agrees with the
  upstream v0.31.8...v0.31.9 diff: it adds `project.reassign` and
  `settings.fixCertificateConflicts`. The certificate conflict endpoints
  repair the Traefik files of a host and stay unmodeled. The census of a
  fresh v0.31.11 install (2026-12-11) adds only
  `organization.updateSignInRequirement`. The census of a fresh v0.31.12
  install (2026-12-15) is identical to the v0.31.11 census. See
  `internal/client/doc.go`, "v0.31.9 census", "v0.31.11 census", and
  "v0.31.12 census".
- The Go toolchain moves to 1.26.12 for GO-2026-7049, GO-2026-7051, and
  GO-2026-7052 in `net/http`, and `golang.org/x/net` moves to v0.64.0 for
  GO-2026-7051 and GO-2026-7052.

## [1.13.1] - 2026-12-09

### Security

- The lockfile of the `pulumi-dokploy` npm SDK moves `cross-spawn`
  from 7.0.6 to 7.1.2. 7.0.6 has GHSA-ghv9-86vm-4v8m (command injection on
  Windows). The provider binary does not change.

## [1.13.0] - 2026-12-04

### Added

- `swarm.log_driver` on `dokploy_application` and the six database
  resources: the log driver of the swarm service (`name`, and an optional
  `options` map). It needs Dokploy v0.31.7 or later.
- `dokploy_destination`: `encryption_enabled`, `encryption_key`, and the
  write-only `encryption_key_wo` with `encryption_key_wo_version`. Dokploy
  encrypts the backups that it writes to the destination. Dokploy cannot
  change a stored key, so a new key replaces the destination. The
  `dokploy_destination` data source returns `encryption_enabled`. It needs
  Dokploy v0.31.8 or later.
- The usage guide shows the swarm settings that the Dokploy v0.31.8 High
  Availability switch writes. The provider does not model the switch,
  because it writes the same columns as `replicas` and `swarm`.

### Changed

- The stated compatibility pin moves from Dokploy v0.31.6 to v0.31.8. The
  endpoint census of a fresh v0.31.8 install (2026-12-04) agrees with the
  upstream v0.31.6...v0.31.8 diff. The cloud server endpoints are for
  Dokploy Cloud only and stay unmodeled. See `internal/client/doc.go`,
  "v0.31.7 census" and "v0.31.8 census".
- A v1.12 state plans no change.

## [1.12.1] - 2026-12-01

### Changed

- The stated compatibility pin moves from Dokploy v0.31.4 to v0.31.6. The
  endpoint census of a fresh v0.31.6 install (2026-12-01) agrees with the
  upstream v0.31.4...v0.31.6 diff. The new `shmSize` column on applications
  and databases stays unmodeled; the update endpoints keep its stored value.
  See `internal/client/doc.go`, "v0.31.6 census".
- `dokploy_user`: since Dokploy v0.31.5, `password` must have an uppercase
  letter, a lowercase letter, a digit, and a special character. The
  attribute description now says so.
- The README and the guides use the `~> 1.12` constraint, and the upgrade
  guide has a v1.12 section.

### Fixed

- `dokploy_registry` with `password_wo`: on Dokploy v0.31.6, an update with
  no new password version stored an empty password, because `registry.all`
  no longer returns the password. The update now leaves the password out,
  and Dokploy keeps the stored one. `verify_connection` checks only an
  update that sends a password; the `docker login` of the update still
  checks the stored one.

## [1.12.0] - 2026-11-23

### Added

- `dokploy_application`, `dokploy_compose`, and their data sources: the
  sensitive, read-only `refresh_token` attribute holds the token of the
  deploy webhook (#138). A rotation in the Dokploy UI shows on the next
  refresh.

## [1.11.4] - 2026-11-17

### Changed

- The stated compatibility pin moves from Dokploy v0.31.2 to v0.31.4. The
  endpoint census of a fresh v0.31.4 install (2026-11-17) agrees with the
  upstream v0.31.2...v0.31.4 diff. `registry.update` no longer accepts
  `organizationId` and `createdAt`; the provider sent neither. The sandboxes
  and the Dokploy Cloud onboarding endpoints are runtime or cloud-only
  features, so they stay unmodeled. See `internal/client/doc.go`, "v0.31.4
  census".

### Fixed

- `dokploy_ai`: since Dokploy v0.31.3, a change of `api_url` with
  `api_key_wo` and an unchanged `api_key_wo_version` failed with "Changing the
  API URL requires entering the API key again". The provider now sends the
  write-only key again when `api_url` changes.

## [1.11.3] - 2026-11-15

### Changed

- The stated compatibility pin moves from Dokploy v0.31.0 to v0.31.2. The
  endpoint census of a fresh v0.31.2 install (2026-11-15) agrees with the
  upstream v0.31.0...v0.31.2 diff. v0.31.1 is a security release that removes
  many server-managed fields from the update endpoints. The provider sent
  none of them, so no attribute changes. The project export and import and
  the server connect command of v0.31.2 are one-shot operations, so they stay
  unmodeled. See `internal/client/doc.go`, "v0.31.2 census".
- The Go toolchain moves to 1.26.11 for GO-2026-6859 in `net/http`.

### Fixed

- `dokploy_volume_backup`: since Dokploy v0.31.1 the volume must belong to the
  service, either through a `dokploy_mount` of type `volume` or, for a
  database, the `<app_name>-data` volume that Dokploy creates. The
  description of `volume_name` and the examples now show this rule. Reference
  `dokploy_mount.<name>.volume_name`, so that Terraform creates the mount
  before the backup.

## [1.11.2] - 2026-11-07

### Changed

- golang.org/x/net moves to v0.62.0 for GO-2026-6860 and GO-2026-6866 in
  `html`. `govulncheck` showed that the provider does not call the affected
  code.

## [1.11.1] - 2026-11-07

### Added

- Each release publishes the Pulumi SDK `pulumi-dokploy` to npm, so SST and
  Pulumi TypeScript programs can use the provider (#126).

## [1.11.0] - 2026-11-05

### Added

- `dokploy_telemetry_provider` resource and data source (Dokploy v0.31.0): a
  destination for the container logs and the host metrics that a Vector agent
  ships. The nine types are Loki, Datadog, Better Stack, Elasticsearch,
  Splunk HEC, AWS CloudWatch, Prometheus remote write, New Relic, and
  InfluxDB. `api_key` and `api_secret` have write-only companions. Dokploy
  never returns `endpoint`, `api_key`, or `api_secret`, so each update sends
  them again, and an import leaves them null.
- `telemetry_provider_ids` on `dokploy_web_server_settings` starts the Vector
  agent on the Dokploy host with the selected providers. An empty set stops
  the agent.
- `pull_images` on `dokploy_compose` and its data source: each deploy pulls
  the latest images. Defaults to `false`.
- `custom_name` on `dokploy_backup`, `dokploy_web_server_backup`, and the
  `dokploy_backup` data source: the name part of each backup file.

### Changed

- The stated compatibility pin moves from Dokploy v0.30.10 to v0.31.0. The
  endpoint census of a fresh v0.31.0 install (2026-11-05) agrees with the
  upstream v0.30.10...v0.31.0 diff. The new server security, service
  transfer, backup download, and account deletion endpoints, and the
  optional OVH `zone` of the DNS providers, stay unmodeled. See
  `internal/client/doc.go`, "v0.31.0 census".
- `dokploy_ai` keeps `api_key` from the configuration. Dokploy v0.31.0
  returns the key masked, so an import leaves `api_key` null.
- The indirect Go modules move to their latest versions, among them
  golang.org/x/net v0.61.0, google.golang.org/grpc v1.84.0 and
  github.com/hashicorp/go-plugin v1.8.0.

### Fixed

- `dokploy_libsql` creates a service on Dokploy v0.31.0 without
  `docker_image`. Dokploy v0.31.0 rejects a create without the image, so the
  provider now sends the Dokploy default,
  `ghcr.io/tursodatabase/libsql-server:v0.24.32`. With v1.10.1 and earlier,
  set `docker_image` to create a LibSQL service on v0.31.0.
- `dokploy_ai` no longer fails with "inconsistent values for sensitive
  attribute" on Dokploy v0.31.0, which masks `api_key` on each read.
- The `dokploy_domain` data source with `host` alone skips a service that
  another client deletes during the lookup. Dokploy v0.31.0 answers HTTP 404
  for the domains of a deleted service.

## [1.10.1] - 2026-10-24

### Changed

- The stated compatibility pin moves from Dokploy v0.30.8 to v0.30.10. The
  endpoint census of a fresh v0.30.10 install (2026-10-24) is byte-identical
  to the v0.30.8 snapshot. The upstream v0.30.8...v0.30.10 diff agrees: it
  moves Node to 24.22.1 and fixes a template card in the UI.
- The Go toolchain moves to 1.26.10. `govulncheck` reported GO-2026-6809 in
  the Go 1.26.9 `crypto/x509` package. It reports none now.

### Fixed

- Retain state on ambiguous missing-record responses and invalid resource
  reads. Single-record reads verify the requested identity, and confirmed
  resource-absence envelopes still reconcile deletion. Preserve the documented
  organization membership 403 mapping and connection-test error diagnostics.

## [1.10.0] - 2026-10-20

### Added

- Compose `delete_volumes`: set it explicitly to `false` to retain volumes
  when deleting a stack. The default remains `true`, including on import.
  Changing this policy alone does not call Dokploy or deploy the stack.
  Retained volumes need separate backup and cleanup ownership.

### Changed

- golang.org/x/crypto moves to v0.58.0.

### Fixed

- `dokploy_compose` and `dokploy_libsql`: a change of only `deploy_on_change`,
  `deployment_timeout` or (compose) `fresh_volumes` no longer calls Dokploy
  or starts a deploy. The provider saves the new value in the state only.
  `dokploy_application` and the database resources already worked this way.
- `dokploy_project` and its data source: the `environments` list has a fixed
  order now. The default environment is first, then the others sort by name.
  Dokploy returns the environments in no fixed order, so a refresh could
  reorder the list and change `environments[0]`.

## [1.9.1] - 2026-10-13

### Changed

- The Go toolchain moves to 1.26.9, and x/net moves to v0.60.0.
  `govulncheck` reported nine reachable vulnerabilities in the Go 1.26.6
  standard library (`net/http`, `net/textproto`, and `crypto/tls`). It
  reports none now.

## [1.9.0] - 2026-10-02

### Added

- `dokploy_web_server_settings` resource: the settings of the Dokploy host.
  It manages the dashboard domain (`host`, `https`, `certificate_type`,
  `lets_encrypt_email`), `server_ip`, `enable_docker_cleanup`,
  `log_cleanup_cron`, and `builds_concurrency`. Declare it once for each
  installation. `terraform destroy` removes it from the state only, and the
  server keeps the current values.
- `icon` on `dokploy_application` and on the `dokploy_application` data
  source: the service icon in the Dokploy UI, as on `dokploy_compose`. An
  omitted `icon` clears the icon, and a state from v1.8.0 plans no change.
- `shared_with_organization` on `dokploy_gitlab_provider`,
  `dokploy_bitbucket_provider`, and `dokploy_gitea_provider`: share the
  provider with every member of the organization, through
  `gitProvider.toggleShare`. If you omit the attribute, the provider keeps
  the server value, so a provider shared in the Dokploy UI plans no change.
- `dokploy_patch` resource and data source: a file change that Dokploy
  applies to the repository of an application or a compose service before
  each build (`create`, `update`, or `delete` one file). Dokploy adds a
  final newline to a non-empty content when it updates the patch; the
  provider treats the two values as equal.

### Changed

- A change of `environment_id` on `dokploy_application`, `dokploy_compose`,
  `dokploy_postgres`, `dokploy_mysql`, `dokploy_mariadb`, `dokploy_mongo`,
  `dokploy_redis`, and `dokploy_libsql` now moves the service in place
  through the Dokploy `move` endpoint. Before, the change replaced the
  service, and a database lost its data. The container, its volumes, and
  `app_name` stay as they are, and the move does not deploy.

## [1.8.0] - 2026-09-30

### Added

- `swarm` on `dokploy_application` and on the six database resources
  (`dokploy_postgres`, `dokploy_mysql`, `dokploy_mariadb`, `dokploy_mongo`,
  `dokploy_redis`, and `dokploy_libsql`) (#69): the Docker Swarm settings of
  the service, as typed attributes with the Docker key names. The eleven
  attributes are `health_check`, `restart_policy`, `placement`,
  `update_config`, `rollback_config`, `mode`, `labels`, `network`,
  `endpoint_spec`, `ulimits`, and `stop_grace_period`; durations are in
  nanoseconds, as Docker takes them. An omitted block clears every setting,
  and a state from v1.7.0 plans no change. The update endpoints do not
  deploy, so a swarm change reaches the service at the next deploy and
  counts as a change for `deploy_on_change`.
- A plan-time error when a configuration sets both `replicas` and
  `swarm.mode` (#69). Dokploy uses the mode and ignores `replicas`, so the
  pair has no single meaning. Set `swarm.mode.replicated.replicas` instead.
- `verify_connection` on `dokploy_registry`, `dokploy_destination`,
  `dokploy_ai`, `dokploy_gitlab_provider`, `dokploy_bitbucket_provider`,
  `dokploy_gitea_provider`, and the twelve `dokploy_<channel>_notification`
  resources (#67). When it is `true`, the provider calls the Dokploy test
  endpoint of the record and a failure stops the apply with the server
  message. The registry, destination, AI, and notification checks run
  before the write; the three git provider checks take the id of a stored
  record, so they run after it. A notification check sends a real test
  message. A Gitea check fails until a person authorizes the OAuth
  application in the Dokploy UI. The attribute is optional without a
  default, so a state from v1.7.0 plans no change. The error text of a
  failed destination check has both credentials redacted.
- `dokploy_web_server_backup` resource (#68): a scheduled backup of the
  Dokploy host itself (its internal database and configuration directory)
  to a `dokploy_destination`, with `cron_expression`, `prefix`, `enabled`,
  `include_encryption_key`, and `keep_latest_count`. It is a separate type
  from `dokploy_backup` because it has no parent service. More than one
  web-server backup can exist.
- Twenty data sources for the records that had none (#66):
  - the service children `dokploy_mount`, `dokploy_port`,
    `dokploy_redirect`, `dokploy_security`, `dokploy_backup`,
    `dokploy_volume_backup`, and `dokploy_schedule`, each looked up by `id`
    or by the parent id and a distinguishing attribute;
  - `dokploy_ai`, by `id` or `name`, without `api_key`;
  - the twelve `dokploy_<channel>_notification` data sources, by `id` or
    `name`, without the webhook URL, token, password, or custom headers.

  No data source exposes a secret: `dokploy_security` has no password and
  `dokploy_backup` has none of the compose database credentials.

### Changed

- The stated compatibility pin moves from Dokploy v0.30.7 to v0.30.8. The
  endpoint census of a fresh v0.30.8 install (2026-09-30) is byte-identical
  to the v0.30.7 snapshot. The upstream v0.30.7...v0.30.8 diff agrees: it
  changes only the Dokploy Cloud dashboard (a HubSpot chat widget).
- The documentation: every resource page shows an `import` block before
  the CLI command, and the pages of `dokploy_application`,
  `dokploy_postgres`, `dokploy_registry`, `dokploy_destination`,
  `dokploy_slack_notification`, `dokploy_web_server_backup`, and
  `dokploy_domain` have a second, complete example. The guides cover
  swarm, the connection checks, the Dokploy host backup, and the new data
  sources, and the upgrade guide has a v1.8.0 section. The README and
  CONTRIBUTING.md are rewritten; CONTRIBUTING.md explains the pull request
  steps and the signed-commit rule.

### Fixed

- The examples of `dokploy_server` and of its data source, and the import
  addresses of the twelve notification resources, did not match the
  schema.

## [1.7.0] - 2026-09-19

### Added

- `compose_database_user`, `compose_database_password`, and
  `compose_database_root_password` on `dokploy_backup` (#71): the
  credentials of the dump command for a database inside a `dokploy_compose`
  service. Dokploy stores them in the `metadata` field of the backup record,
  and reads them for a compose backup only; a database parent carries its
  own. The engine in `compose_database_type` says which attributes apply:
  the user for `postgres`, the user and the password for `mariadb` and
  `mongo`, the root password for `mysql`. The provider requires them at plan
  time for that engine and rejects them otherwise. The two passwords have
  write-only companions (`compose_database_password_wo` and
  `compose_database_root_password_wo`, each with a `_wo_version`), because
  `backup.one` returns them in cleartext. The Dokploy update endpoint
  replaces the credentials as a whole, so every update resends them, and a
  write-only password with nothing new to send resends the stored value.

### Fixed

- A `dokploy_backup` with `service_type = "compose"` applied without
  credentials, and every run of it failed on the server (#71): Dokploy
  builds no dump command for a compose backup whose `metadata` is null. The
  provider sent null on every create and update. A configuration from
  v1.6.0 that has a compose backup now fails at plan time until it sets the
  credentials of its engine; a database parent needs no change.

### Changed

- The stated compatibility pin moves from Dokploy v0.30.6 to v0.30.7
  (README, the badge, and the provider index page). The endpoint census
  snapshot was regenerated from a fresh v0.30.7 install (2026-09-19). It
  gains one entry, `stripe.startFreeTrial` (Dokploy Cloud billing); no
  endpoint the provider sends to gained or lost a request field. The
  upstream v0.30.6...v0.30.7 diff agrees: it changes the billing, trial,
  and onboarding UI only. The acceptance suite for this release ran against
  a fresh v0.30.7 install.

## [1.6.0] - 2026-09-17

### Added

- `dokploy_tag` resource and data source (#63): an organization-level
  label with a `name`, unique in the organization, and an optional `color`
  that Dokploy stores as is. The data source looks a tag up by `id` or by
  `name`.
- `tag_ids` on `dokploy_project` and its data source (#63): the set of tags
  that the project carries. The provider sends the whole set through
  `tag.bulkAssign`, which replaces the assignments in one call, so the
  assignments in Dokploy match the set exactly. An omitted attribute clears
  them. A project created before v1.6.0 and a configuration without the
  attribute plan no change.

### Fixed

- The registry pages of the `dokploy_domain`, `dokploy_compose`,
  `dokploy_certificate`, `dokploy_registry`, and `dokploy_vault_provider`
  data sources had no subcategory, so the sidebar listed them outside their
  groups.

## [1.5.0] - 2026-09-17

### Added

- `env` on `dokploy_project` and its data source (#54): the project-level
  variables that a service reads through the `${{project.KEY}}` syntax. An
  environment does not inherit them into its own `env`. The create endpoint
  stores the value, and the update endpoint takes `""` for a clear, like
  `env` on `dokploy_environment`.
- `builds_concurrency` on `dokploy_server` and its data source (#54). It is
  optional and computed: Dokploy sets `1` on a new server, a configured
  value goes out through `server.updateBuildsConcurrency` after the create
  and after a change, and an omitted attribute keeps the server value. The
  minimum is `1`.
- `fresh_volumes` on `dokploy_compose` (#54), a provider-only bool next to
  `deploy_on_change` that recreates the volumes of the stack on each deploy
  the provider starts. Defaults to `false`. A change of the attribute alone
  starts no deploy.
- `github_url` on the `dokploy_github_provider` data source (#54): the base
  URL of a GitHub Enterprise instance, null for github.com.

## [1.4.0] - 2026-09-17

### Added

- `title`, `subtitle`, `preview_deployments`, `rollback`, `build_server_id`,
  `build_registry_id`, `clean_cache`, and `drop_build_path` on
  `dokploy_application`, and the same fields on its data source (#52).
  `preview_deployments` holds the settings of the pull-request previews
  (`enabled`, `env`, `build_args`, `build_secrets` with a `build_secrets_wo`
  companion, `certificate_type`, `custom_cert_resolver`, `https`, `labels`,
  `limit`, `path`, `port`, `require_collaborator_permissions`, `wildcard`);
  `rollback` holds `enabled` and `registry_id`. Both blocks are optional:
  an omitted block writes the Dokploy defaults, because `application.update`
  keeps a value that the request leaves out. The preview deployment records
  and the rollback itself stay imperative operations of the Dokploy UI. The
  data source leaves out the preview build secrets.
- Data sources `dokploy_domain`, `dokploy_compose`, `dokploy_certificate`,
  `dokploy_registry`, and `dokploy_vault_provider` (#53). Each one looks a
  record up by `id` or by name, and errors when more than one record
  matches. `dokploy_domain` looks up by `host`, with an optional
  `application_id` or `compose_id` filter; without a filter it reads the
  domains of every service in the organization, because Dokploy has no
  endpoint that lists every domain. `dokploy_compose` looks up by `name`
  within an `environment_id`, like `dokploy_application`. The secret fields
  stay out: the certificate private key, the registry password, and the
  vault provider config blocks are not part of the data sources.

## [1.3.0] - 2026-09-16

### Added

- `command`, `args`, `cpu_limit`, `cpu_reservation`, `memory_limit`,
  `memory_reservation`, and `replicas` on `dokploy_postgres`,
  `dokploy_mysql`, `dokploy_mariadb`, `dokploy_mongo`, and `dokploy_redis`,
  and on their data sources (#51). The attributes match the ones on
  `dokploy_application` and `dokploy_libsql`: `replicas` defaults to `1`,
  and each one starts a redeploy on change, because Dokploy writes them
  into the swarm service only at deploy. The four limits are whole numbers
  in strings, memory in bytes and CPU in nano-CPUs, and the provider
  rejects any other shape at plan time (see Fixed below). The create
  endpoints do not accept them, so a first apply that sets any of them
  runs create, then update, before the deploy. Dokploy
  accepts a `null` for `replicas` and stores `0`, which would scale the
  service to zero tasks; the provider always sends the concrete value.
- `replica_sets` on `dokploy_mongo` and its data source (#51). It defaults
  to `false`, goes out on create and on update, and starts a redeploy on
  change. A toggle on a running instance converges in place, in both
  directions, so it does not replace the resource. The README coverage
  gap for it is gone.
- `phase` and `aws_parameter_store` config blocks on `dokploy_vault_provider`
  (#50). `phase` connects a Phase.dev application (`token` or `token_wo`,
  `app_id`, `env`, and the server-defaulted `path` and `api_url`); it needs
  Dokploy v0.30.5 or later. `aws_parameter_store` connects AWS Systems
  Manager Parameter Store (`region`, `access_key_id`, `secret_access_key`
  or `secret_access_key_wo`, and the optional `endpoint` and
  `parameter_path`); it needs Dokploy v0.30.6 or later. A `parameter_path`
  must start with `/`, and the provider reports any other value at plan
  time. The exactly-one-of rule now covers eight blocks. Dokploy masks the
  secret of both types on read, like the other six, so the same
  write-only and import rules apply. The README coverage gap for the two
  types is gone.

### Fixed

- The descriptions of `cpu_limit`, `cpu_reservation`, `memory_limit`, and
  `memory_reservation` on `dokploy_application` and `dokploy_libsql`, and
  on the `dokploy_libsql` data source, claimed Docker notation such as
  `"512m"` or `"0.5"`. Dokploy reads each value with `parseInt` and hands
  the result to swarm as raw bytes or nano-CPUs, so `"512m"` deploys as
  512 bytes and fails the 4 MiB minimum, and `"0.5"` parses as `0` and
  sets no limit. The descriptions now state the real units and give
  whole-number examples. The five database engines, which gain the
  attributes in this release, also reject any other shape at plan time.

### Changed

- The endpoint census now also guards the dialect B endpoints: the create
  and update pair of the five classic database engines, `application`,
  `domain`, `environment`, and `project` (#51). Every field those
  endpoints accept is either on the request struct or recorded in the
  exemption list with its reason, so a Dokploy release that adds a field
  fails the test instead of going unnoticed.

## [1.2.0] - 2026-09-15

### Fixed

- `dokploy_backup` with `service_type = "compose"` (#45, fix by
  @brennanneoh in #46). Dokploy needs two separate facts for a backup of a
  database inside a compose service: `backupType = "compose"` names the
  parent kind, and `databaseType` names the real engine, one of
  `postgres`, `mysql`, `mariadb`, `mongo`, `libsql`. The provider sent
  `databaseType = "compose"`, which `backup.create` rejects with an HTTP
  400. The other option, `service_type` set to the engine, put the compose
  id in the engine's own id column, and the next read failed with a 404.
  The new attribute `compose_database_type` carries the engine. It is
  required when `service_type` is `compose` and rejected otherwise, at plan
  time. The read side now derives `service_type` from `backupType` and
  reads the engine back into `compose_database_type`. The client also
  resolves the parent of a compose-backed record from `composeId` instead
  of the column that `databaseType` names. The schema version moves to 2;
  a version 0 or version 1 state upgrades with an empty plan.

## [1.1.1] - 2026-09-10

### Changed

- The stated compatibility pin moves from Dokploy v0.30.5 to v0.30.6
  (README, the badge, and the provider index page). The endpoint census
  snapshot was regenerated from a fresh v0.30.6 install (2026-09-10) and
  is identical to the v0.30.5 snapshot: no endpoint gained or lost a
  request field. The upstream v0.30.5...v0.30.6 diff agrees. Three
  changes sit below the request schema and were probed live:
  `organization.create` and `organization.update` reject an empty name
  with an HTTP 400, so `dokploy_organization` reports an empty `name` at
  apply; `vaultProvider` gains an eighth type, `aws-parameter-store` (AWS
  Systems Manager Parameter Store), which `dokploy_vault_provider` does
  not model yet, like `phase`; and a Dockerfile build with no
  `build.context_path` now uses the directory of the Dockerfile as the
  build context, where v0.30.5 used the repository root. The
  `context_path` description on `dokploy_application` records that
  change; set `.` to keep the repository root on every release. The
  `dnsProvider` surface gains the `infomaniak` and `ovh` types and stays
  unmodeled. The acceptance suite for this release ran against a fresh
  v0.30.6 install.

## [1.1.0] - 2026-09-08

### Added

- `app_name_prefix` on `dokploy_compose`, `dokploy_application`,
  `dokploy_postgres`, `dokploy_mysql`, `dokploy_mariadb`, `dokploy_mongo`,
  `dokploy_redis`, and `dokploy_libsql` (#41, the feature that #39 asked
  for). Dokploy builds every app name as `<prefix>-<six random characters>`
  at create, and the UI lets you type the prefix apart from the display
  name. The attribute gives the same control: `name = "glitchtip"` with
  `app_name_prefix = "glitchtip-app03-dfw"` stores the app name
  `glitchtip-app03-dfw-<suffix>`, which hostnames and connection strings
  use. It defaults to `name`. Use lowercase letters, digits, dots,
  underscores, and hyphens, 56 characters at most; the server lowercases
  the seed, so this rule keeps the configured value equal to the stored
  one. A change replaces the resource, because Dokploy fixes the app name
  at create. The provider derives the state value from `app_name`, so an
  imported resource shows no diff when the configuration matches the
  stored app name.
- A Changelog page in the registry docs, under Guides. `make docs`
  generates it from this file.

### Changed

- The `app_name` description and the plan-time error for a configured
  `app_name` point at `app_name_prefix`.

## [1.0.1] - 2026-09-08

### Fixed

- `app_name` on `dokploy_compose`, `dokploy_application`, and the six
  database engines (#39). Dokploy appends a random suffix to any app name
  it receives on create and ignores the field on update, so a configured
  value could never match the stored one. The apply failed with "Provider
  produced inconsistent result after apply" and left the resource tainted.
  The provider now rejects a configured `app_name` at plan time with a
  message that says why. The attribute keeps its shape. When you omit it,
  the create request seeds the server with `name`, so a generated app name
  reads `<name>-<suffix>` instead of a random phrase, as `dokploy_libsql`
  already did. A resource that the failure left tainted: remove `app_name`
  from the configuration, then run `terraform untaint <address>`; the next
  plan is empty.

## [1.0.0] - 2026-09-05

The first stable release. It has no configuration change: every attribute
from v0.13.0 keeps its shape, and a v0.13.0 state loads with an empty plan.
From this release the provider follows semantic versioning. The Stability
section of the README and of the provider index states the rules.

### Changed

- The Go toolchain moves to 1.26.6, and grpc, x/net, x/text, and x/crypto
  move to their current versions. `govulncheck` reported six reachable
  vulnerabilities on the v0.13.0 build: four in the Go 1.26.5 standard
  library, one in grpc, and one in x/net and the standard library. It
  reports none now. The `vuln` job in `test.yml` and `make vuln` run it on
  every pull request.
- Every resource and data source page on the registry carries a
  subcategory. The sidebar groups the 46 resources and the 19 data sources
  into twelve sections instead of one list.
- Compatibility, checked on 2026-09-05: the project and destination
  packages of the acceptance suite pass on Terraform 1.5.7 and on OpenTofu
  1.12.6 with the provider binary from this repository. CI runs the suite on
  Terraform 1.16.1. The provider is not on the OpenTofu registry yet.
- `dogfood/generate_imports.py` enumerates the v0.13 resources: SSH keys,
  servers, registries, certificates, GitLab, Bitbucket, and Gitea
  providers, notifications, AI settings, organizations, and the permissions
  of each member. It lists a user as a comment, because Dokploy never
  returns a password.
- Upgrade tests for `dokploy_project` and `dokploy_application`: v0.13.0
  from the registry creates the record, and the local build plans no
  change. Unit tests cover the flatten and lookup functions of the gitlab,
  gitea, certificate, ai, and destination resources and of the
  organization, user, and git-provider data sources.
- Repository files: `SECURITY.md`, an issue template for bugs and one for
  features, a pull request template with the touchpoint list, and a
  Dependabot configuration for the Go modules and the actions.

### Fixed

- `dokploy_application`: the `registry_id` description no longer says that
  the provider has no registry resource. `dokploy_registry` exists since
  v0.13.0.
- `dokploy_environment_variables`: the `environment_id` description is one
  sentence again.

## [0.13.0] - 2026-09-05

The coverage release before v1.0.0. It has no breaking change: every
attribute from v0.12.0 keeps its shape, and a v0.12.0 state loads with an
empty plan. It closes the gaps between this provider and the other Dokploy
providers on the registry.

### Added

- Servers and keys: `dokploy_ssh_key` and `dokploy_server`, each with a
  data source. The server resource stores the record; the setup that installs
  Docker on the machine stays a step in the Dokploy UI.
- `dokploy_registry` (a container registry login; Dokploy runs `docker
  login` on create and update), `dokploy_certificate` (a TLS certificate for
  Traefik), and `dokploy_ai` (an OpenAI-compatible endpoint for the AI
  features).
- Git providers: `dokploy_gitlab_provider`, `dokploy_bitbucket_provider`,
  and `dokploy_gitea_provider`, each with a data source that reports
  `is_configured`. `dokploy_application` and `dokploy_compose` gain the
  `gitlab`, `bitbucket`, and `gitea` source blocks.
- Twelve notification resources, one per channel: `dokploy_slack_notification`,
  `dokploy_discord_notification`, `dokploy_telegram_notification`,
  `dokploy_email_notification`, `dokploy_resend_notification`,
  `dokploy_gotify_notification`, `dokploy_ntfy_notification`,
  `dokploy_mattermost_notification`, `dokploy_lark_notification`,
  `dokploy_teams_notification`, `dokploy_pushover_notification`, and
  `dokploy_custom_notification`. They share the eight event flags.
- Organization and access: `dokploy_organization` (with a data source that
  also returns the active organization), `dokploy_user` (an account with an
  initial password and a member role; with a data source), `dokploy_user_permissions`
  (the full permission set of a member; destroy resets it), and
  `dokploy_api_key` (the key is kept as a sensitive value; every input
  replaces the key; no import).
- `dokploy_environment_variables`: a map that owns the `env` text of an
  application, a compose, or an environment.
- Every new secret has a write-only companion (`<name>_wo` and
  `<name>_wo_version`), listed in the secrets guide.
- The Usage examples guide, with six complete configurations.

### Changed

- The client recovers the id of a record whose create endpoint returns no
  body (SSH keys, notifications, AI settings, GitLab and Bitbucket providers)
  from a list diff, and tells a concurrent sibling apart by the request
  fields instead of failing.
- The acceptance suite publishes a `registry:2` container on the Docker
  daemon's loopback for the registry tests, and generates SSH key pairs
  through `sshKey.generate`.

### Known limits

- A GitLab or Gitea connection needs one authorization in the Dokploy UI
  before a deploy can clone from it.
- `dokploy_user` cannot change a password: Dokploy has no reset endpoint
  for another user, so a password change replaces the account.
- `dogfood/generate_imports.py` does not enumerate the new resources.

## [0.12.0] - 2026-09-05

The hardening release before v1.0.0. It has no breaking change: every
attribute from v0.11.0 keeps its shape, and a v0.11.0 state loads with an
empty plan. The acceptance suite proves that with the v0.11.0 provider from
the registry, on every resource that gains an attribute here.

### Added

- Write-only secrets. Every sensitive attribute that a resource sends to the
  server has a write-only companion: `<name>_wo` (write-only, sensitive) and
  `<name>_wo_version` (a number). Terraform keeps a write-only value out of
  the plan and the state, and the provider keeps the server's value out of
  the state on every refresh. A new value reaches the server when
  `<name>_wo_version` changes. The pairs:
  - `database_password_wo` on the six database engines, and
    `database_root_password_wo` on `dokploy_mysql` and `dokploy_mariadb`.
  - `access_key_wo` and `secret_access_key_wo` on `dokploy_destination`.
  - `password_wo` on `dokploy_security`.
  - The secret of each `dokploy_vault_provider` config block:
    `hashicorp.token_wo`, `infisical.client_secret_wo`,
    `aws.access_key_id_wo`, `aws.secret_access_key_wo`,
    `doppler.service_token_wo`, `azure.client_secret_wo`, and
    `scaleway.secret_key_wo`. The Dokploy API masks these secrets on read,
    so the provider sends the companion's value on every update, and the
    version only starts an update when nothing else changed.

  The plain attributes stay. `database_password`, `access_key`,
  `secret_access_key`, `password`, and the vault secrets turn Optional; a
  validator still demands exactly one of the plain attribute and its
  companion. A write-only value needs Terraform 1.11 or later. A
  configuration without the companions works on Terraform 1.5 as before.
  See the [secrets guide](docs/guides/secrets.md#write-only-companions).
- `dogfood/generate_imports.py` enumerates `dokploy_compose` (with its
  domains, mounts, and backups) and `dokploy_network`, lists vault providers
  as comments, and skips a compose without a usable source.

### Changed

- The Get started guide states the two API key shapes. A key from the UI
  with "Enable Rate Limiting" off, its default, has no limit. A key from a
  raw `user.createApiKey` call gets 10 requests per 24 hours, then `401`.
- `dokploy_libsql`: on Dokploy v0.30.5 a replica needs the `command`
  override to replicate. Dokploy stores the role and the primary URL and
  passes them to the container, but starts `sqld` with a fixed command that
  reads neither. The resource note, the `sqld_node`, `sqld_primary_url`, and
  `command` descriptions, the example, and the README say so.
- The README and the provider index state the support policy: the
  acceptance suite runs on the latest Dokploy release, and the provider
  targets the pinned version. Older servers are untested.
- CI: the acceptance workflow installs one pinned Terraform CLI (1.16.1)
  instead of one download per test package, and pulls the seven suite
  images before the tests start. `acceptance/up.sh` forwards
  `DOKPLOY_VERSION`, so a rig at the pinned or an older Dokploy version can
  be built.

### Fixed

- The eight `*.deploy` calls get a 10-minute deadline. The old 60-second
  client timeout failed a `dokploy_libsql` create while the server finished
  the deploy.

## [0.11.0] - 2026-09-05

The last minor release with breaking changes before v1.0.0. The
[upgrade guide](docs/guides/upgrading.md) shows the old and the new
configuration for each breaking change.

### Breaking

- `dokploy_backup`: the `schedule` attribute is now `cron_expression`, the
  name that `dokploy_schedule` and `dokploy_volume_backup` already use. The
  Dokploy wire field is unchanged. The schema version moves to 1, and a
  state upgrader moves the value to the new name, so a state from v0.10.4
  loads without an error. Rename the attribute in your configuration; a
  configuration that still sets `schedule` fails at plan time with an
  unsupported-argument error. The acceptance suite proves the upgrade: it
  creates the backup with v0.10.4 from the registry, then plans with the
  local build and the new name, and the plan is empty.
- The `dokploy_libsql` data source no longer exposes `database_password`.
  The five engine data sources never did; one convention now covers all
  six. `database_user` stays. A configuration that references the
  attribute fails at plan time with an unsupported-attribute error. Read
  the password from the `dokploy_libsql` resource instead.
- `dokploy_compose` no longer has `isolated_deployment` and
  `isolated_deployments_volume`. Dokploy deprecated Isolated Deployment in
  v0.30.0; `service_networks` replaces it. The provider no longer sends
  `isolatedDeployment` and `isolatedDeploymentsVolume` to `compose.update`,
  and the server keeps the stored values (dialect B, verified live on
  v0.30.5). The schema version moves to 1, and a state upgrader drops the
  two attributes from a v0.10.4 state, so the state loads and the plan is
  empty. The acceptance suite proves it against v0.10.4 from the registry.
  Remove the two attributes from your configuration.

### Added

- `dokploy_project` and the `dokploy_project` data source expose
  `production_environment_id`: the id of the environment that carries the
  server's `isDefault` flag. Dokploy creates that environment with the
  project and names it `production`. The provider selects it with the
  flag, not with the name, so a rename of the environment does not change
  the value. When no environment carries the flag, the attribute is null
  and the provider adds a warning. Use it in place of the
  `[for e in dokploy_project.example.environments : e.id if e.name == "production"][0]`
  expression. On the resource, the attribute keeps its prior value in the
  plan of a project update. That matters: `environments` is unknown in the
  plan of every project update, so the for-expression also becomes
  unknown, and an unknown `environment_id` forces a replacement of the
  service that references it. Live check on the rig (Dokploy v0.30.5): a
  change to the project description planned a destroy and re-create of an
  application that used the for-expression. With
  `production_environment_id` the same change planned an in-place project
  update only. Move every `environment_id` to the new attribute.

### Changed

- CI: the test and acceptance workflows pin `actions/checkout` v7.0.1 and
  `actions/setup-go` v7.0.0, which run on Node.js 24. GitHub printed a
  Node.js 20 deprecation notice on every run with the v4 and v5 pins. The
  release workflow moves its pins in its own change.
- Every example and guide uses `dokploy_project.example.production_environment_id`
  in place of the `[for e in ... : e.id if e.name == "production"][0]`
  expression, and the `environment_id` descriptions of `dokploy_application`,
  `dokploy_compose`, `dokploy_libsql` and the five engine resources point at
  the new attribute. The Get started guide explains when the `environments`
  list is still the right tool, and why a `for` expression over it forces a
  replacement of the service on every project update.

## [0.10.4] - 2026-09-04

### Changed

- The documentation now follows ASD-STE100 Simplified Technical English:
  active voice, simple tenses, short sentences, one instruction per
  sentence, and consistent terms. This covers the README, CONTRIBUTING,
  the provider index page, the four guides, the dogfood README, every
  resource and data source description that renders into the registry
  pages, and the comments in the examples. The examples also use neutral
  names in place of the maintainer's own project names. The guide titles
  change to "Get started" and "Adopt an existing Dokploy server"; the
  page paths and anchors are unchanged. No schema, default, or behavior
  changes.

## [0.10.3] - 2026-09-04

### Changed

- The stated compatibility pin moves from Dokploy v0.30.3 to v0.30.5
  (README and the provider index page). The endpoint census snapshot
  now comes from a fresh v0.30.5 install (2026-09-04). The upstream
  v0.30.3...v0.30.5 diff carries four request-schema changes, none on
  a request struct this provider transmits: `compose.deploy` and
  `compose.redeploy` accept an optional `freshVolumes` flag (a one-shot
  `docker compose down --volumes` before the deploy, which this
  provider never sends), `application.deployNginxQuickstart` is a new
  onboarding mutation, the `dnsProvider` record endpoints accept
  `proxied` and nine record types, and the Gotify and ntfy notification
  endpoints accept `serverThreshold`. Two changes sit below the request
  schema and were probed live: `vaultProvider` gains a seventh type,
  `phase` (Phase.dev), which `dokploy_vault_provider` does not model
  yet; and every database engine's deploy now waits up to 45 seconds
  for the swarm service to converge, so a container that never starts
  fails the deploy call with a `did not converge` error and status
  `error` instead of a false `done`. The acceptance suite for this
  release ran against a fresh v0.30.5 install.

### Fixed

- Documentation sweep. `dokploy_application`: the `env` and
  `build.type` descriptions no longer claim that `build_secrets`,
  `heroku_version` and `railpack_version` are unexposed; all three have
  been schema attributes since v0.4.0. `dokploy_compose`: the import
  example names a label the example configuration defines, and
  `trigger_type` lists its two values. `dokploy_mount`, the adopting
  guide and the dogfood README: the auto-created data mount note now
  covers `dokploy_libsql` (live-verified: `<appName>-data` at
  `/var/lib/sqld`). `dokploy_vault_provider`: registry descriptions no
  longer cite internal development files, and the resource description
  names the unmodeled `phase` type. README, the provider index page and
  the four guides: the version constraint examples move from `~> 0.6`
  to `~> 0.10`; "five engines" becomes six wherever LibSQL is included;
  the index page lists networks and vault providers; the README's
  coverage gaps add DNS providers and the Phase vault type and name
  every by-name data source; the adopting guide and the dogfood README
  state that `generate_imports.py` does not enumerate compose services,
  networks or vault providers; the deploy guide records the v0.30.5
  convergence wait, the `freshVolumes` flag, and that the MariaDB and
  MongoDB default images are still missing on v0.30.5.

## [0.10.2] - 2026-09-01

### Changed

- The stated compatibility pin moves from Dokploy v0.30.2 to v0.30.3
  (README and the provider index page). The endpoint census snapshot
  now comes from a fresh v0.30.3 install (2026-09-01). The upstream
  v0.30.2...v0.30.3 diff carries two request-schema changes, both on
  endpoints this provider does not call: `domain.validateDomain`
  replaces `serverIp` with `serverId`, and `network.resync` is a new
  operational mutation. The network read shape gains a nullable
  `dockerId` field on all three read paths (live-probed); this client
  leaves it unmodeled and decodes past it. The OpenAPI route now
  rejects oversized request bodies with HTTP 413; every payload this
  provider sends is far below the limit. No request struct this
  provider transmits changed. The acceptance suite for this release
  ran against a fresh v0.30.3 install.

## [0.10.1] - 2026-08-30

### Changed

- The stated compatibility pin moves from Dokploy v0.30.0 to v0.30.2
  (README and the provider index page). The endpoint census snapshot
  was already taken against v0.30.2 (2026-08-19). The upstream
  v0.30.0...v0.30.2 diff was re-read for this release and carries no
  request-schema changes: `project.all` narrows its response columns
  for restricted members, the GitHub webhook applies its preview limit
  only to new pull requests, and stack deploys stop quoting `.env`
  values. None of these touch a request struct this provider
  transmits. The acceptance suite for this release ran against a fresh
  v0.30.2 install.

## [0.10.0] - 2026-08-22

### Added

- `dokploy_vault_provider` resource: create, update, and destroy a
  secret-vault connection Dokploy can pull runtime secrets from at deploy
  time, one of six provider types - `hashicorp` (also covers OpenBao),
  `infisical`, `aws`, `doppler`, `azure`, `scaleway` - each its own typed,
  mutually exclusive config block. `assignments` links the vault provider
  to projects and, optionally, specific environments within them; an
  empty list is legal. `verify_connection` is opt-in (default `false`)
  and, when set, calls `vaultProvider.testConnection` against the real
  vault before Create or Update writes anything, so a bad credential or
  an unreachable server fails the apply instead of creating a broken
  vault provider.

  Dokploy masks every secret field as the literal string `********` on
  every read - create, read, and update alike - so this provider cannot
  detect a config value changed in the Dokploy UI, and `terraform import`
  cannot recover a config block; the first apply after import re-writes
  it in full from configuration. A server-side defect independent of
  this - `vaultProvider.create`'s duplicate-name rejection is a raw HTTP
  500 that leaks the failed request's secrets in cleartext, observed on
  doppler and hashicorp - is guarded on two sides: a best-effort
  name-uniqueness pre-check runs before any secret reaches the server,
  and every server error text reaching a diagnostic in Create, Update,
  and the `verify_connection` check is scrubbed of every configured
  secret value first - Read and Delete carry no secrets. A scrubbed
  secret in an error message reads as `(redacted)`.

### Notes

- This closes the wave-6 slate. `vaultProvider.listSecretNames` and all
  `dnsProvider` endpoints stay unmodeled by decision: `listSecretNames`
  is read-only UI surface with no Terraform-shaped use, and DNS belongs
  to the official `cloudflare`/`aws` providers, not this one.

## [0.9.0] - 2026-08-20

### Added

- `dokploy_network` resource: create and destroy Docker networks (bridge or
  overlay) with `internal`, `attachable`, `enable_ipv4`/`enable_ipv6`,
  `mtu`, and `ipam` address pools. Networks are immutable - Dokploy has no
  `network.update` endpoint - so every attribute is `RequiresReplace` and
  changing any of them replaces the network. `network.remove` succeeds even
  while a network is still attached to an application; the reference is
  left dangling until that application is next updated or redeployed.

- `dokploy_network` data source: look up a network by id or name, for
  networks created or imported in the Dokploy UI. `ipam` is not exposed -
  a consumer needs only the id to attach a service to the network.

### Notes

- `network.import`, `network.recreate`, and `network.networksToSync` stay
  unmodeled. They are UI conveniences: `network.import` adopts a
  Docker-level network into Dokploy's database, which a Terraform resource
  cannot address until it has a Dokploy id, and Terraform already expresses
  a rebuild through replace or taint without needing `network.recreate`.
  Replace/taint and the `dokploy_network` data source cover both - see the
  resource docs for the import workaround.
- The `dnsProvider` endpoints stay unmodeled by decision: DNS belongs to
  the official `cloudflare`/`aws` providers, not this one. `vaultProvider`
  lands as `dokploy_vault_provider` in v0.10.0 (wave 6c).

## [0.8.0] - 2026-08-19

### Added

- Dokploy v0.30.0 support. The census pin for endpoint fields moves from
  v0.29.13 to v0.30.0. Wave 6a probed the acceptance rig at v0.30.2, the
  installer's current v0.30.x build at the time, and the census snapshot
  reflects that probe. `docs/index.md` now states the v0.30.0 pin. Newer
  releases stay untested until the acceptance suite exercises them.

- `network_ids` and `detach_dokploy_network` on `dokploy_application`,
  the five database engines (`dokploy_postgres`, `dokploy_mysql`,
  `dokploy_mariadb`, `dokploy_mongo`, `dokploy_redis`), and
  `dokploy_libsql`. These attributes attach a service to extra Docker
  networks beyond the default `dokploy-network`, or detach that default
  network. A network attachment change applies on the next deploy, not
  on apply - the same rule `env` and `build_secrets` already follow.
  `network_ids` rejects an empty set at plan time; omit the attribute
  instead.

  Verified live against v0.30.2, 2026-08-19: an explicit `null` request
  clears the field to a stored `null`, never back to the fresh-create
  default of `[]`. The read path maps both shapes to the same Terraform
  value, or every plan after a clear would show a spurious diff.

- `service_networks`, `create_env_file`, and `icon` on `dokploy_compose`.
  `service_networks` is compose's per-service form of `network_ids`:
  each entry names one compose service and the network ids to attach to
  it, with its own `detach_dokploy_network` toggle, and it applies on
  the next deploy too. `create_env_file` writes the environment
  variables to a `.env` file for the compose project; it defaults to
  `true`, the same as the server's fresh-create default. `icon` sets
  the service icon shown in the Dokploy UI, as an icon name or a data
  URI up to 2 MB.

  `create_env_file` on compose does not follow dialect A:
  `compose.saveEnvironment` and `compose.update` keep the stored value
  when the request omits the key. `application.saveEnvironment` returns
  an HTTP 400 on the same omission.

- `enabled` on `dokploy_domain`. `false` removes the domain's route from
  Traefik but keeps its configuration, so a later apply can re-enable
  the domain without new certificates or paths. `enabled` defaults to
  `true`, the server's own default on a bare create.

  `domain.create` cannot express `enabled = false` in one call - the
  field exists only on `domain.update`. The resource creates the domain
  enabled first, then disables it in a second call when the
  configuration sets `enabled = false`.

### Deprecated

- `isolated_deployment` and `isolated_deployments_volume` on
  `dokploy_compose`. Dokploy deprecates Isolated Deployment upstream in
  v0.30.0; use `service_networks` instead. Both attributes still work -
  Dokploy still accepts and stores them - and this provider keeps them
  until Dokploy removes them upstream.

### Notes

- Dokploy v0.30.0 introduces new `network`, `dnsProvider`, and
  `vaultProvider` routers. These are not resources in this release.
  They land as resources in v0.9.0 and v0.10.0 (waves 6b and 6c).

## [0.7.0] - 2026-08-12

### Added

- `dokploy_libsql` resource and data source: a Dokploy LibSQL (`sqld`)
  database service - a distributed SQLite database.

  It sits outside the shared `database.Kind` abstraction the other five
  engines use, even though Dokploy treats it as a database engine in every
  other sense - it has `database_user`/`database_password` and its own
  `saveEnvironment` endpoint. Three server behaviours break the shared
  abstraction: `libsql.create` returns the literal `true` rather than the
  created record, so the resource has to locate it itself the same way
  `dokploy_backup` does; `libsql.saveExternalPorts` carries three ports
  (`external_port`, `external_admin_port`, `external_grpc_port`) where
  `Kind.SaveExternalPort` only models one; and `sqld_node`, `sqld_primary_url`
  and `enable_namespaces` are fields none of the five engines have, one of
  them a bool, which `Kind.CredentialAttrs` cannot express.

  Clearing all three external ports at once takes two `saveExternalPorts`
  calls, not one: the server 400s a single request that nulls all three
  ports together ("Either externalPort, externalGRPCPort or
  externalAdminPort must be provided"), so a full clear is split
  two-then-one.

  Three cross-field rules are enforced at plan time, not left for the server
  to reject at apply: `sqld_node = "replica"` requires `sqld_primary_url`; a
  non-replica - including the default, `"primary"` - must NOT set
  `sqld_primary_url`; and a replica cannot set any of the three external
  ports at all, since Dokploy rejects every `saveExternalPorts` call while
  `sqld_node` is `replica`, regardless of which ports the request carries. A
  transition from `primary` into `replica` clears the external ports before
  flipping `sqld_node`, not after - `libsql.update` accepts the flip while
  ports are still set server-side, and flipping first would leave those
  ports permanently stuck, since a replica rejects the very call that would
  clear them.

  `app_name` is Computed-only, the only attribute in this provider that
  works this way. `libsql.create` requires a non-empty `appName` on every
  call and always appends a random, server-generated suffix to whatever it
  receives, even a caller-supplied literal, so a configuration-supplied
  value could never match what the server actually stores. The resource
  seeds the create call from `name` and reads back the server's suffixed
  value instead.

  Replica mode is modelled and its cross-field rules are enforced, but it is
  not functionally verified: no replica has been stood up against a real
  primary to confirm it actually deploys and replicates.

- Four guides on the registry: getting started, adopting an existing Dokploy
  instance, deploy semantics, and secrets and sensitive values. The
  `-generate-config-out` limitation affecting all five database engines, and
  the `dogfood/` harness that works around it, are now documented where a
  provider user will find them rather than only in `dogfood/README.md`.

### Changed

- The README's known-limitations list is redistributed. Operational warnings
  moved into the guide that covers them; schema and coverage gaps remain in
  the README under **Coverage gaps**. Nothing was dropped.
- The registry landing page (`templates/index.md.tmpl`) still carried the old
  **Known limitations** section, in phrasings the README triage above had
  already superseded, and it linked to none of the four new guides. Replaced
  with a **Guides** list and the same **Before you start** set the README
  gained. The one rule that existed nowhere else in user-facing form - that a
  database engine owns its data mount - was carried into the adopting guide
  first, and now states both halves explicitly: do not import that mount, and
  do not declare one in fresh configuration either.
- The README's guide links are relative repository paths rather than
  `registry.terraform.io/.../latest/docs/guides/...` URLs. `latest` is
  v0.6.0, which predates these guides, so every one of those links would have
  404'd until a release ships.
- `dokploy_project.example.environments[0].id` is replaced with the
  order-independent `[for e in ... : e.id if e.name == "production"][0]`
  filter across the guides and all 8 `examples/` files, and the reference
  docs are regenerated to match. `BuildEnvironments` appends environments in
  the API's response order with no sort, so `[0]` is not pinned to
  `production` and silently misroutes once a project has a second
  environment; the guides now name it as an anti-pattern, so the examples had
  to stop demonstrating it.

## [0.6.0] - 2026-07-29

### Added

- `dokploy_compose`: a Dokploy compose service - a `docker-compose` project or
  a Docker Swarm `stack`.

  Exactly one of the `github`, `git` or `raw` source blocks is required. `raw`
  carries the compose file inline; the other two fetch it from a repository.
  GitLab, Bitbucket and Gitea sources are **not** modelled, matching
  `dokploy_application` and for the same reason: no instance has been available
  to observe their shapes against.

  A `dokploy_domain` can now be attached to a compose service through
  `compose_id` and `service_name`. That pathway has existed since v0.1.0 for a
  resource that did not exist yet.

  Three server behaviours worth knowing, all found by acceptance tests going
  red rather than by reading the API:

  - `command` **replaces** the deploy invocation rather than adding to it.
    Setting it to anything that does not itself deploy the stack makes every
    deploy fail.
  - `compose_path` cannot be cleared: the server rejects an empty string, so
    the attribute is `Optional+Computed` and reverts to `./docker-compose.yml`
    rather than to null.
  - `auto_deploy` and `trigger_type` are genuinely nullable server-side, while
    `enable_submodules`, `randomize`, `isolated_deployment` and
    `isolated_deployments_volume` are not - the latter four accept a null and
    silently store `false`, so they default to `false` instead.

  `compose.deploy`, `compose.import`, `compose.randomizeCompose` and the rest
  of the imperative family are deliberately not exposed, per the standing rule
  that imperative operations are not Terraform resources.

- `dokploy_destination` **data source**: resolves an existing S3-compatible
  backup destination by `name` or by `id`.

  The use case is a shared backup target created once and referenced from
  several projects, so `dokploy_backup.destination_id` and
  `dokploy_volume_backup.destination_id` stop being hardcoded opaque ids.

  `access_key` and `secret_access_key` are deliberately **not** exposed.
  `destination.one` returns both in cleartext, but a data source exists to be
  referenced, and copying a shared target's credentials into every consumer's
  state widens their blast radius for no gain. The resource still carries
  them.

  Dokploy does not enforce name uniqueness on destinations, so an ambiguous
  name is an error naming the match count, never `[0]`.

### Changed

- An unexempted `types.StringPointerValue` in `internal/resources` or
  `internal/datasources` now fails the build. Dokploy returns a literal `""`
  for an optional string cleared through its UI where a field never set
  returns `null`, and `StringPointerValue` preserves the `""`, producing a
  `"" -> null` diff no apply can settle. `acf76ab` fixed this as a manual
  sweep in v0.4.0; nothing enforced it until now. No user-visible behaviour
  change - `dokploy_schedule`, `dokploy_backup` and `dokploy_volume_backup`
  were already correct, and now have tests saying so.

## [0.5.0] - 2026-07-28

### Added

- `dokploy_backup`: a scheduled logical dump of a database to an
  S3-compatible destination.

  It does **not** accept a `redis` parent, and rejects one at plan time with
  a message pointing at `dokploy_volume_backup` — Dokploy has no logical
  dump for Redis. Backing up the Dokploy instance itself (its `web-server`
  backup type) is also not exposed: that has no parent service and needs its
  own validation path.

  `service_type` derives Dokploy's `databaseType` and `backupType`; neither
  is exposed. Setting them independently is what allows a record whose type
  and parent disagree — `backup.update` accepts `databaseType` while
  carrying no parent field at all, so it can flip the discriminator while
  leaving every id column untouched.

  `include_encryption_key` defaults to `true` and is **always transmitted**.
  Dokploy stores `true` for a newly created backup but `false` whenever an
  update omits the key, so a request that left it out would silently turn
  encryption-key inclusion off on a record created with it on.

- `dokploy_volume_backup`: a scheduled archive of a Docker volume to an
  S3-compatible destination.

  It accepts a **redis** parent, which `dokploy_backup` will not: a volume
  snapshot copies the volume as-is and works for any service that has one,
  while a logical dump needs engine support Dokploy does not have for Redis.
  The two routers genuinely disagree about this, and the enum sets prove it.

  `service_id` and `service_type` force replacement — `volumeBackups.update`
  sets the parent column it is given without clearing the others, verified
  live, so a retarget would leave the record owned by two services.

  `enabled` defaults to `true` for the same reason as `dokploy_schedule`.
  `turn_off` is passed through to Dokploy's `turnOff` field and always sent
  concretely, because the server coerces both an absent key and an explicit
  null to `false`.

- `dokploy_schedule`: a cron job Dokploy runs against an application, a
  compose service, a remote server, or the Dokploy host itself.

  `schedule_type = "dokploy-server"` takes no `service_id` — it runs against
  the Dokploy host and has no parent service. Every other type requires one.
  Both halves are enforced at apply time, since the rule depends on another
  attribute's value and the stock config validators cannot express that.

  `enabled` defaults to `true`. Dokploy leaves it null when a schedule is
  created through the API alone, which is neither on nor off; a schedule
  declared in configuration that silently never fires is the worse failure.

  `schedule_type` and `service_id` force replacement. Dokploy's update
  endpoint sets the parent column it is given without clearing the others,
  so a retarget would leave the record owned by two parents at once — the
  same defect `dokploy_mount` documents.

## [0.4.0] - 2026-07-28

### Added

- `dokploy_github_provider` **data source**, resolving a GitHub App's name to
  the id `dokploy_application.github.github_id` expects — so that id stops
  being an opaque literal pasted into configuration.

  Two things it does not do, both deliberate. It is not a *resource*:
  Dokploy's API has no `github.create` and installing a GitHub App is a
  browser flow, so a resource would lie about being able to converge. And it
  covers GitHub only, though Dokploy also has gitlab, bitbucket and gitea
  providers — none of those has been observed live (the acceptance rig has
  no provider of any type), and inferring three response shapes from this one
  is the assumption the endpoint census exists to prevent.

  Note `id` is the `githubId`, not the `gitProviderId`. Dokploy keeps both,
  an application references the former, and passing the latter is accepted
  by validation and then fails with an HTTP 500 because the foreign key is
  only enforced at the database layer. The data source exposes the generic
  record separately as `git_provider_id`.

- `dokploy_destination` resource: an S3-compatible bucket Dokploy writes
  backups to (Cloudflare R2, AWS, DigitalOcean Spaces, MinIO, ...). The
  attribute is `provider_name`, not `provider`, because `provider` is a
  reserved meta-argument in Terraform configuration. `access_key` and
  `secret_access_key` are marked sensitive, though Dokploy stores and
  returns both in cleartext to anyone with API access.

  `destination.create` also accepts a `server_id`, which this resource does
  not expose: the read endpoints never return it, so a value written there
  could not be confirmed on refresh and every plan would show a diff.
  Exposing it needs a read path Dokploy does not currently offer.

- `dokploy_port`, `dokploy_redirect` and `dokploy_security` resources, for an
  application's published ports, Traefik regex redirects, and HTTP basic-auth
  credentials. All three share one generic implementation parameterised by a
  `Kind` descriptor: probed live, they agree on everything the resource layer
  touches (a single `applicationId` parent, flat records, a dialect A update
  requiring the full field set, and the `.delete` verb). They diverge only in
  their response envelopes, which stays in the client where it is visible.

  Two consequences worth knowing:

  - `redirects.create` and `security.create` return the literal `true`
    rather than the record, and Dokploy has no endpoint to look either up by
    its fields, so the provider identifies a newly created record by diffing
    the application's child list around the call. Creates are serialised per
    application to keep that exact; if something outside the apply creates a
    sibling at the same moment, the provider errors rather than binding to a
    record it cannot prove is its own.
  - `dokploy_security.password` is stored and returned by Dokploy in
    cleartext. The attribute is marked sensitive, but anyone with API access
    to the instance can read it.

- `dokploy_mount` resource: volume, bind and file mounts attached to an
  application, any database engine, a compose service or a libsql instance.
  Two things about it are worth knowing before you use it:

  - **`service_id` and `service_type` force replacement.** Dokploy's
    `mounts.update` sets the parent column you name *without clearing the
    others*, so retargeting through it leaves the record owned by two
    services at once (verified live, v0.29.13, 2026-07-28). The client
    cannot express a retarget at all.
  - **Database services create their own data mount.** A fresh
    `dokploy_postgres` already owns a volume mount for its data directory
    the moment it is created. That mount belongs to the server — do not
    import it or declare it here.

  Per-`type` field rules (`host_path` for `bind`, `volume_name` for
  `volume`, `content` + `file_path` for `file`) are enforced by the
  provider at plan time. They are provider policy, not a server contract:
  Dokploy accepts a `bind` mount with no host path and stores it broken.

- `dokploy_application` gains nine operational attributes on the
  `application.update` path: `auto_deploy`, `replicas`, `cpu_limit`,
  `memory_limit`, `cpu_reservation`, `memory_reservation`, `command`, `args`
  and `registry_id`. The four resource limits are **strings** in Dokploy's
  schema (Docker-style `"0.5"` / `"512m"`), not numbers. `replicas` and
  `auto_deploy` are Optional+Computed with defaults of `1` and `true`;
  Dokploy's schema has no null variant for `replicas`, so it always holds a
  concrete value. `registry_id` takes a literal id — this provider has no
  registry resource yet.

- `dokploy_application` gains eight attributes for fields it previously sent
  to the server without modelling them: top-level `watch_paths`,
  `build_secrets` (Sensitive), `create_env_file` and `enable_submodules`;
  `trigger_type` (`push` or `tag`) inside the `github` block; and
  `is_static_spa`, `heroku_version` and `railpack_version` inside `build`.

### Fixed

- **`dokploy_application` no longer overwrites four settings on every apply.**
  Dokploy's `application.save*` endpoints transmit every key on every call
  (dialect A in `internal/client/doc.go`), so any field the resource did not
  model was written blind. Verified live against v0.29.13 on 2026-07-28, the
  damage was:

  - `watch_paths` — sent as an explicit JSON null on every apply, clearing
    whatever was configured in the Dokploy UI.
  - `build_secrets` — hardcoded `nil`, same effect.
  - `create_env_file` — hardcoded `true`, so a value of `false` set in the UI
    was silently flipped back on the next apply.
  - `trigger_type` — never sent, but Dokploy applies *and writes* its schema
    default, so omitting the key overwrote the stored value rather than
    preserving it.

  Two further fields, `enable_submodules` and `is_static_spa`, were never
  wiped — Dokploy leaves them out of the endpoint's SQL `SET` list when the
  request omits them — but were unmanageable. Both are now attributes.

  The `heroku_buildpacks` / `railpack` builder version was likewise always
  reset to the server default; `heroku_version` and `railpack_version` now
  control it.

- Internal, no user-visible effect: `application.saveEnvironment` was built
  as an inline `map[string]any`, which is invisible to reflection and so hid
  its two hardcoded literals from every guard in the client package. It is
  now a struct, and three tests keep this class of bug from recurring:
  `TestEndpointFieldCensus` diffs each write endpoint's request struct
  against the server's own OpenAPI field list (distilled into
  `internal/client/testdata/endpoint-fields.json`),
  `TestDialectARequestsCarryNoBlindFields` requires every dialect A request
  to be a fully-tagged struct registered in both guard tables, and
  `TestSaveRequestsReadEveryFieldFromTheModel` builds each request from a
  fully-populated model and fails if any field comes out unset.

### Fixed

- **Optional strings that Dokploy stores as `""` no longer diff forever.**
  Dokploy represents an unset optional string two ways in the same record: a
  field never set reads back as JSON null, a field set and then cleared
  through the UI reads back as a literal `""`. The provider preserved the
  `""`, while Terraform configuration that omits the attribute holds null —
  so `description`, `env`, `build_args`, `build.build_stage`, `server_id`,
  and the `dokploy_domain` custom-resolver fields could each produce a
  `"" -> null` diff that no apply could settle.

  `internal/resources/environment` had the rule right for `env` since wave 2;
  the siblings did not. It is now `tfutil.StringOrNull`, used by every
  resource and data source on every optional-string read path.

  Invisible on the acceptance rig, which creates every record through the API
  and therefore only ever sees null. It surfaced the first time wave 3 ran
  the round-trip against a production instance whose project and
  applications had been created through the Dokploy UI: a four-resource diff
  that could not be applied away.

- `dogfood/dry-run.sh` no longer patches an EMPTY live value into generated
  configuration. `--patch-sensitive` backfills sensitive attributes that
  Terraform's config generation leaves as `null # sensitive`; writing `""`
  for a live value that is empty produced a permanent `null -> ""` diff,
  because the provider maps `""` to null on read. Only Optional sensitive
  attributes can be legitimately empty, and for those null is already the
  correct encoding. Found by the same production round-trip: `build_secrets`
  is empty on both live applications.

### Changed

- `port.one` reports a missing record as HTTP **400**, not 404 — the only
  read endpoint of six probed that does. It is now mapped to the provider's
  not-found error, so a port deleted outside Terraform is reconciled as
  drift instead of failing the next apply. Non-not-found 400s from that
  endpoint stay errors.
- `internal/client/doc.go` corrected: Dokploy *does* serve an OpenAPI
  document, at `GET /api/trpc/settings.getOpenApiDocument`. The old claim
  that it "does not serve that document at all" generalised from the
  `/api/openapi.json` routes, which do 404. Its response schemas remain
  empty objects — hence the hand-written client — but its request field
  lists are complete, and the census above consumes them.

## [0.3.0] - 2026-07-27

### Added

- `dokploy_mysql` resource and data source, the first of wave 2's additional
  database engines. Diverges from `dokploy_postgres` in one field:
  `database_root_password` is server-generated when left unset, settable, and
  clearable, but changing it (like `database_password`) only takes effect on
  the next deploy.
- `dokploy_redis` resource and data source. Redis has no `database_name`,
  `database_user` or `database_root_password` field at all — it exposes no
  credential attributes beyond the shared `database_password`; its schema is
  the uniform database attribute set with zero engine-specific additions.
- `dokploy_mariadb` resource and data source. Field-for-field identical to
  `dokploy_mysql`: `database_root_password` is server-generated when left
  unset, settable, and clearable, but changing it only takes effect on the
  next deploy. MariaDB's server-side default `docker_image` (`mariadb:6`)
  does not exist on Docker Hub; set an explicit tag such as `mariadb:11.4`.
- `dokploy_mongo` resource and data source, the last of wave 2's database
  engines. Diverges from every other engine: no `database_name` and no
  `database_root_password` field at all — its only credential attribute is
  `database_user`. Dokploy's MongoDB `replicaSets` option is not exposed as
  a Terraform attribute (every instance is created in standalone mode).
  MongoDB's server-side default `docker_image` (`mongo:15`) does not exist
  on Docker Hub; set an explicit tag such as `mongo:7`.

### Changed

- Internal: `dokploy_postgres` and the four new engines above now share one
  generic, `Kind`-parameterized resource and data-source implementation
  instead of five near-duplicates. No behavior or schema-shape change for
  `dokploy_postgres`; the only doc changes are the `env` attribute's clearing
  caveat (below) and its data source's description noting that any
  `Sensitive` credential attribute is exposed but marked `Sensitive` (true of
  every engine's data source; postgres itself has none).
- Names are not unique in Dokploy. Every data source that looks up by name
  (project, environment, application, and — as of this wave — all five
  database engines) errors when more than one record matches, rather than
  silently picking one.
- `domain_type` now uses `UseStateForUnknown`. Both of its inputs
  (`application_id`, `compose_id`) require replace, so it is provably
  immutable, and it no longer surfaces a spurious diff on the plan after an
  apply.
- The `env` attribute description, on `dokploy_environment` and every
  database engine, now documents that omitting it and setting it to `""` are
  indistinguishable on read — both come back null; use omission, not `""`,
  to clear it.
- Internal tooling, no user-visible effect: `make hooks` now works from a
  git worktree (it previously checked for a `.git` directory, which a
  worktree does not have); the pre-commit secret scan detects a pre-8.19
  `gitleaks` binary (missing the `git` subcommand the hook uses) and reports
  the version mismatch plainly instead of misreporting it as a found secret;
  and the `application`/`project`/`environment`/`domain`/`postgres`/
  `deployment` client tests now assert HTTP method and path, matching the
  bar every database-engine client test already held itself to.

### Fixed

- `dogfood/dry-run.sh` (this repo's live-server round-trip harness; not part
  of CI) previously could not complete for any stack containing a database
  engine resource: `terraform plan -generate-config-out` refuses to write a
  value for a `Sensitive` schema attribute, and `database_password` is both
  `Required` and `Sensitive` on every engine, so Terraform Core rejected the
  generated config before the provider ever ran. The harness now patches
  those attributes back in from the same live, read-only API it already
  calls, then continues the round-trip — this strengthens the assertion
  rather than weakening it (see `dogfood/README.md` for the full analysis).
  Not a provider bug: `dokploy_postgres` has shipped with this exact schema
  shape since wave 1; the gap was simply never exercised end-to-end against
  a live server until this wave ran the harness against a stack containing a
  database engine for the first time.

## [0.2.0] - 2026-07-27

### Added

- `dokploy_environment` resource and data source. Environments sit between a
  project and its services; wave 0 exposed them only as a read-only list on
  `dokploy_project`.
- `dokploy_domain` resource, for attaching hostnames to applications and
  compose services.
- Name-based lookup on the `dokploy_application` and `dokploy_postgres` data
  sources, via `environment_id` + `name`.
- `dogfood/`, a read-only harness that checks the provider can round-trip a
  live stack with an empty plan.

### Notes

- Dokploy refuses to delete a project's default `production` environment.
  Destroying a `dokploy_environment` with `is_default = true` fails with an
  explanatory error; use `terraform state rm`, or destroy the whole project.
- `dokploy_environment` has no `created_at`. Dokploy's read endpoint does not
  return one, though its create and update endpoints do.
- `dokploy_domain.middlewares` is read-only until the provider gains
  middleware resources.
- Environment, application and postgres names are not unique in Dokploy. The
  data sources that look them up by name error on multiple matches rather
  than picking one. Domain hosts are not unique either (the same host may be
  attached to more than one domain), but there is no `dokploy_domain` data
  source, so nothing looks a domain up by host.

## [0.1.0] - 2026-07-25

### Added

- Provider scaffold with `endpoint` / `api_key` / `insecure` configuration and `DOKPLOY_ENDPOINT` / `DOKPLOY_API_KEY` fallbacks.
- Resources: `dokploy_project`, `dokploy_application` (github/git/docker sources), `dokploy_postgres` — all with `terraform import` support.
- Data sources: `dokploy_project` (by id or name), `dokploy_application`, `dokploy_postgres`.
- Deploy-on-change engine: `deploy_on_change` (default `true`) and `deployment_timeout` (default `15m`) on service resources.

### Known limitations

- `dokploy_application` manages an application's source, build and environment
  configuration wholesale. Two Dokploy settings it does not expose — **watch
  paths** and **build secrets** — are sent as empty on every apply, so any value
  configured for them in the Dokploy UI is overwritten. The builder version for
  the `heroku_buildpacks` and `railpack` build types is likewise always reset to
  the server default. Manage an application either in Terraform or in the
  Dokploy UI, not both.
- Dokploy rate-limits API keys server-side and reports the limit as `401
  Unauthorized` rather than `429`. Large configurations may need an API key with
  rate limiting disabled.
- `terraform import` seeds the provider-only `deploy_on_change` and
  `deployment_timeout` with their schema defaults, since nothing server-side
  records them.

### Compatibility

- Developed and tested against Dokploy v0.29.13.
