---
page_title: "Dokploy Provider"
description: |-
  Manage Dokploy projects, environments, applications, compose stacks, databases, Swarm settings, domains, backups, the Dokploy host backup, schedules, networks, remote servers, SSH keys, registries, certificates, git providers, notifications, secret managers, telemetry providers, users, and API keys with Terraform.
---

# Dokploy Provider

Manage [Dokploy](https://dokploy.com) resources with Terraform:

- **Projects and environments**, with tags and with environment variables that services can reference
- **Applications** from a GitHub App, a GitLab project, a Bitbucket repository, a Gitea repository, an Azure DevOps repository, a plain git repository, or a Docker image, with preview deployment, rollback, build server settings, and Docker Swarm settings (replicas, rolling updates, health checks, placement)
- **Compose services**: `docker-compose` projects and Docker Swarm stacks, from the same sources or an inline compose file
- **Preview deployments**: a copy of an application that runs one branch or one image tag on its own domain
- **Patches**: file changes that Dokploy applies to the repository of an application or a compose service before each build
- **Databases**: PostgreSQL, MySQL, MariaDB, MongoDB, Redis, and LibSQL, with the same Swarm settings
- **Routing**: domains, published ports, Traefik redirects, HTTP basic auth, and TLS certificates
- **Storage**: bind, volume, and file mounts on any service
- **Backups**: S3-compatible destinations, scheduled database dumps, Docker volume archives, and a scheduled backup of the Dokploy host
- **Schedules**: cron jobs on a service, a database, a remote server, or the Dokploy host
- **Networks**: Docker bridge and overlay networks, attached to any service
- **Servers**: remote worker and build servers, the SSH keys that reach them, and the settings of the Dokploy host (dashboard domain, server IP, cleanup, build concurrency, telemetry providers)
- **Telemetry**: Loki, Datadog, Better Stack, Elasticsearch, Splunk HEC, AWS CloudWatch, Prometheus remote write, New Relic, and InfluxDB destinations for the container logs and host metrics that a Vector agent on the Dokploy host ships
- **Git providers**: GitLab, Bitbucket, Gitea, and Azure DevOps connections, and lookups of GitHub Apps
- **Registries**: container registry logins for private images and built images
- **Notifications**: Slack, Discord, Telegram, email, Resend, Gotify, ntfy, Mattermost, Lark, Microsoft Teams, Pushover, and custom webhooks
- **Secret management**: connections to HashiCorp Vault or OpenBao, Infisical, AWS Secrets Manager, AWS Systems Manager Parameter Store, Doppler, Azure Key Vault, Scaleway Secret Manager, Phase.dev, and 1Password. Dokploy reads the secrets at deploy time, so the state holds only a reference. See [Read secrets from a secret manager](guides/secrets#read-secrets-from-a-secret-manager)
- **Organization and access**: the organization record and its sign-in requirement, users with an initial password, per-user permissions, and API keys with full or limited access
- **AI settings**: OpenAI-compatible endpoints for Dokploy's AI features
- **Connection checks**: `verify_connection` tests the credentials of a registry, a destination, an AI endpoint, a git provider, a secret manager, or a notification channel, and the SSH connection of a server
- **Lookups**: data sources for a record that Terraform does not own, including the children of a service (mounts, ports, redirects, security, backups, schedules), AI settings, and the notification channels

Each service resource deploys on change. Each resource supports
`terraform import`, except `dokploy_api_key`, whose key Dokploy returns only
once.

The provider works with Terraform 1.5 or later and with OpenTofu. The
[write-only companions](guides/secrets#write-only-companions) (`<name>_wo`)
keep passwords, tokens, and keys out of the state. They need Terraform 1.11 or
later; a configuration without them works on 1.5. The provider targets
**Dokploy v0.32.3**. The acceptance suite tests the pinned Dokploy release on
every pull request and every night. The suite does not test older releases. A
server older than the pinned version can reject a field that a newer Dokploy
introduced. If your server is older, upgrade it to the pinned version or later
before you apply.

## Stability

The provider follows [semantic versioning](https://semver.org) from v1.0.0:

- A minor release adds resources, data sources, and attributes. A
  configuration and a state from the previous minor release load with an
  empty plan.
- A change that removes or renames an attribute, changes a default, or
  changes what an existing attribute does is a breaking change. It needs a
  major release, and the [upgrade guide](guides/upgrading) shows the old and
  the new configuration.
- A deprecated attribute stays for at least one minor release and prints a
  warning at plan time before a major release removes it.
- The Dokploy compatibility pin moves in minor releases.

Set the version constraint to `~> 1.18` to get fixes and additions without a
breaking change. The [changelog](guides/changelog) names every change in
each release.

## Guides

- [Get started](guides/getting-started): configure the provider and apply a
  first project, database, application, and domain.
- [Usage examples](guides/usage-examples): short, complete configurations
  for the common setups: an app from GitLab with Slack alerts, a worker
  server, private images, a teammate with limited access, nightly backups,
  variables as a map, a highly available application with Swarm settings, a
  full stack, the Dokploy host backup, connection checks, and lookups.
- [Adopt an existing Dokploy server](guides/adopting-an-existing-instance):
  import a running server into the state without a rebuild.
- [Deploy semantics](guides/deploy-semantics): `deploy_on_change`,
  `deployment_timeout`, deploy failures, and Swarm changes.
- [Secrets and sensitive values](guides/secrets): environment variables,
  database passwords, backup credentials, and the write-only companions
  that keep a secret out of the state.
- [Upgrade guide](guides/upgrading): what each release needs from your
  configuration. No release after v0.11 has a breaking change.
- [Changelog](guides/changelog): every release, newest first, with the
  attributes it added, changed, or fixed.

## Before you start

These three problems cause the most failures:

1. **Dokploy rate-limits API keys, and an exhausted key returns `401`, not
   `429`.** A large apply can fail with an authentication error on a key that
   works for single requests. See
   [Get started](guides/getting-started#before-your-first-apply-api-key-rate-limits).
2. **`dokploy_application` and `dokploy_compose` own the whole service.** An
   apply of either resource replaces each setting that changed in the Dokploy
   UI. Manage a service in Terraform or in the UI, not in both. See
   [Adopt an existing Dokploy server](guides/adopting-an-existing-instance#decide-what-terraform-owns).
3. **The default `docker_image` for MariaDB and MongoDB does not exist on
   Docker Hub.** Set an explicit tag, or each deploy fails. See
   [Deploy semantics](guides/deploy-semantics#two-engines-whose-default-image-does-not-exist).

## Example Usage

```terraform
provider "dokploy" {
  # If endpoint is unset, the provider reads the DOKPLOY_ENDPOINT environment
  # variable. If api_key is unset, it reads DOKPLOY_API_KEY.
  endpoint = "https://dokploy.example.com"

  # Set insecure = true only for a server with a self-signed certificate.

  # Set headers only for a server behind a proxy such as Cloudflare Access.
  # If headers is unset, the provider reads DOKPLOY_HEADERS, a JSON object.
}
```

<!-- schema generated by tfplugindocs -->
## Schema

### Optional

- `api_key` (String, Sensitive) Dokploy API key. The provider sends it as the `x-api-key` header. If unset, the provider reads the `DOKPLOY_API_KEY` environment variable.
- `endpoint` (String) Base URL of the Dokploy server, for example `https://dokploy.example.com`. If unset, the provider reads the `DOKPLOY_ENDPOINT` environment variable.
- `headers` (Map of String, Sensitive) HTTP headers that the provider adds to every request, for a proxy in front of Dokploy such as Cloudflare Access. A redirect to another host does not get them. The map must not contain `x-api-key`, `User-Agent`, `Content-Type`, or `Host`. If unset, the provider reads the `DOKPLOY_HEADERS` environment variable, which holds a JSON object of strings.
- `insecure` (Boolean) Skip the TLS certificate verification, for self-signed endpoints. Defaults to `false`.


