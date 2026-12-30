#!/usr/bin/env python3
"""Emit Terraform `import` blocks for every live resource this provider supports.

Read-only, like introspect.py: GET requests only, no POST helper exists here.
Output goes to stdout as HCL.

Also doubles, via `--patch-sensitive`, as the fix for a `-generate-config-out`
limitation dry-run.sh hits on every database engine: Terraform Core refuses
to write a value for any `Sensitive` schema attribute into generated config
(`null # sensitive` is emitted instead), and a `null` on a `Required`
attribute (`database_password`, on every engine) is then rejected before the
provider ever runs. Since this script already holds a read-only API key and
already knows how to map a Terraform resource address back to a live `.one`
record, it is the natural place to backfill those `null # sensitive` values
with what the live, read-only API already returns in plaintext (see
dogfood/README.md's "Database engines: the Required+Sensitive gap in
-generate-config-out, and its fix" section for the full analysis of why
this is safe and not a new secrets-exposure surface).
"""

import json
import os
import re
import sys
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

ENDPOINT = os.environ["DOKPLOY_ENDPOINT"].rstrip("/")
API_KEY = os.environ["DOKPLOY_API_KEY"]

# resource type -> (".one" endpoint, id field). Covers every resource type
# this generator ever emits an import block for, not just the database
# engines, so a Required+Sensitive attribute added to any future resource
# type is patched the same way without another hardcoded name.
ONE = {
    "dokploy_project": ("project.one", "projectId"),
    "dokploy_environment": ("environment.one", "environmentId"),
    "dokploy_application": ("application.one", "applicationId"),
    "dokploy_domain": ("domain.one", "domainId"),
    "dokploy_postgres": ("postgres.one", "postgresId"),
    "dokploy_mysql": ("mysql.one", "mysqlId"),
    "dokploy_mariadb": ("mariadb.one", "mariadbId"),
    "dokploy_mongo": ("mongo.one", "mongoId"),
    "dokploy_redis": ("redis.one", "redisId"),
    "dokploy_libsql": ("libsql.one", "libsqlId"),
    "dokploy_mount": ("mounts.one", "mountId"),
    "dokploy_port": ("port.one", "portId"),
    "dokploy_redirect": ("redirects.one", "redirectId"),
    "dokploy_security": ("security.one", "securityId"),
    "dokploy_destination": ("destination.one", "destinationId"),
    "dokploy_backup": ("backup.one", "backupId"),
    "dokploy_schedule": ("schedule.one", "scheduleId"),
    "dokploy_volume_backup": ("volumeBackups.one", "volumeBackupId"),
    "dokploy_compose": ("compose.one", "composeId"),
    "dokploy_network": ("network.one", "networkId"),
    "dokploy_ssh_key": ("sshKey.one", "sshKeyId"),
    "dokploy_server": ("server.one", "serverId"),
    "dokploy_certificate": ("certificates.one", "certificateId"),
    "dokploy_gitlab_provider": ("gitlab.one", "gitlabId"),
    "dokploy_bitbucket_provider": ("bitbucket.one", "bitbucketId"),
    "dokploy_gitea_provider": ("gitea.one", "giteaId"),
    "dokploy_ai": ("ai.one", "aiId"),
    "dokploy_organization": ("organization.one", "organizationId"),
    "dokploy_web_server_backup": ("backup.one", "backupId"),
    "dokploy_tag": ("tag.one", "tagId"),
    "dokploy_patch": ("patch.one", "patchId"),
}
# The twelve notification resources share notification.one. The record
# nests the channel fields (the webhook URL, the token) under the channel
# name, which is the middle of the resource type name.
for _channel in ("slack", "discord", "telegram", "email", "resend", "gotify", "ntfy",
                 "mattermost", "lark", "teams", "pushover", "custom"):
    ONE[f"dokploy_{_channel}_notification"] = ("notification.one", "notificationId")

# registry.one omits the password; only the list carries it (checked live,
# v0.30.5). These records come from a list call with no parameter, and the
# element with the matching id is the record.
LIST_ONE = {
    "dokploy_registry": ("registry.all", "registryId"),
}

# (environment.one's collection key, resource type, id field). Drives the
# per-engine loop in main() below: every database engine only differs in
# these three strings, so a sixth engine is a one-line addition here rather
# than another copy-pasted loop body (wave-2 task 9 carry item C16).
DATABASE_ENGINES = [
    ("postgres", "dokploy_postgres", "postgresId"),
    ("mysql", "dokploy_mysql", "mysqlId"),
    ("mariadb", "dokploy_mariadb", "mariadbId"),
    ("mongo", "dokploy_mongo", "mongoId"),
    ("redis", "dokploy_redis", "redisId"),
    ("libsql", "dokploy_libsql", "libsqlId"),
]


def is_server_created_data_mount(service, mount):
    """A database engine's own data volume, which nothing asked for.

    Creating a dokploy_postgres (or mysql/mariadb/mongo/redis/libsql) makes
    Dokploy attach a volume mount for the container's data directory
    immediately -- verified live on the rig, v0.29.13, 2026-07-28: a freshly
    created postgres already owns volumeName "<appName>-data" at
    /var/lib/postgresql/18/docker. A fresh libsql was verified the same way
    (v0.29.13, 2026-08-12): it owns a volumeName "<appName>-data" mount too.

    It is an ordinary, removable mount, but it belongs to the server, not to
    anyone's configuration. Importing it would put a Terraform resource in
    charge of a volume the engine resource itself recreates, and destroying
    that resource would delete the database's data directory. So the
    generator skips it -- loudly, with a comment in imports.tf, never
    silently.

    The rule is checked, not guessed: type is volume AND volumeName is
    exactly the service's appName plus "-data".
    """
    return (
        mount.get("type") == "volume"
        and mount.get("volumeName") == f"{service.get('appName')}-data"
    )


def emit_mounts(prefix, service, mounts, *, skip_data_mount):
    """Emit import blocks for a service's mounts."""
    for mount in mounts or []:
        mid = mount["mountId"]
        if skip_data_mount and is_server_created_data_mount(service, mount):
            print(
                f"# skipped {mid}: Dokploy created this data volume "
                f"({mount.get('volumeName')}) with the service itself. It is not "
                f"user configuration, and a dokploy_mount managing it would delete "
                f"the database's data directory on destroy."
            )
            continue
        emit("dokploy_mount", label(prefix, mount.get("mountPath") or "mount", mid), mid)


# Recovered from each endpoint's own zod error (v0.29.13, 2026-07-28; the
# database schedules v0.32.1). They are deliberately different: a volume
# backup has no server type.
DATABASE_SCHEDULE_TYPES = {"postgres", "mysql", "mariadb", "mongo", "redis", "libsql"}
SCHEDULE_TYPES = {"application", "compose", "server", "dokploy-server"} | DATABASE_SCHEDULE_TYPES
VOLUME_BACKUP_TYPES = {
    "application", "postgres", "mysql", "mariadb", "mongo", "redis", "compose", "libsql",
}

# sourceType -> the columns behind the Required attributes of the matching
# source block of dokploy_application and dokploy_compose.
SOURCE_COLUMNS = {
    "raw": ("composeFile",),
    "docker": ("dockerImage",),
    "git": ("customGitUrl", "customGitBranch"),
    "github": ("githubId", "owner", "repository", "branch"),
    "gitlab": ("gitlabId", "gitlabOwner", "gitlabRepository", "gitlabBranch",
               "gitlabProjectId", "gitlabPathNamespace"),
    "bitbucket": ("bitbucketId", "bitbucketOwner", "bitbucketRepository",
                  "bitbucketRepositorySlug", "bitbucketBranch"),
    "gitea": ("giteaId", "giteaOwner", "giteaRepository", "giteaBranch"),
    "azure-devops": ("azureDevopsId", "azureDevopsProject", "azureDevopsRepository",
                     "azureDevopsBranch"),
}


def source_gap(detail):
    """Why an application or compose record cannot be imported, or None.

    Both resources require exactly one source block. A record whose source
    columns are still empty, or whose sourceType this provider does not
    model, has no valid Terraform configuration: `-generate-config-out`
    writes a block of null Required attributes and the second plan errors
    (seen live, v0.30.5, 2026-09-05, on a compose created through the API and
    never configured).
    """
    source = detail.get("sourceType")
    if source not in SOURCE_COLUMNS:
        return f"has sourceType {source}, which this provider does not model"
    missing = [c for c in SOURCE_COLUMNS[source] if not detail.get(c)]
    if missing:
        return (f"has sourceType {source} but no {', '.join(missing)} yet; "
                f"configure the source in Dokploy first")
    return None


def emit_schedules(prefix, schedule_type, parent_id):
    """Emit import blocks for the schedules of one parent."""
    try:
        schedules = get("schedule.list", id=parent_id, scheduleType=schedule_type)
    except urllib.error.HTTPError as e:
        # Dokploy before v0.32.1 has no database schedules and answers 400.
        if e.code != 400 or schedule_type not in DATABASE_SCHEDULE_TYPES:
            raise
        return
    for sc in schedules or []:
        sid = sc["scheduleId"]
        emit("dokploy_schedule", label(prefix, sc.get("name") or "schedule", sid), sid)


def emit_patches(prefix, entity_type, entity_id):
    """Emit import blocks for the patches of an application or a compose."""
    for patch in get("patch.byEntityId", id=entity_id, type=entity_type) or []:
        pid = patch["patchId"]
        emit("dokploy_patch", label(prefix, patch["filePath"], pid), pid)


def emit_backup_plane(prefix, service_type, service_id, detail):
    """Emit import blocks for a service's backups, schedules and volume backups.

    Three resources, three DIFFERENT discovery paths, because Dokploy is not
    consistent here (verified live, v0.29.13, 2026-07-28):

      backups        embedded in the parent's own record. There is no
                     backup.all and backup.create returns nothing, so this
                     array is the ONLY place a backup id is enumerated.
      schedules      NOT embedded -- the parent's `schedules` key is null even
                     when schedules exist. Needs schedule.list, which requires
                     id AND scheduleType.
      volumeBackups  NOT embedded either. Needs volumeBackups.list, which
                     requires id AND volumeBackupType.

    Reading only the parent record would silently miss two of the three.
    """
    for b in detail.get("backups") or []:
        bid = b["backupId"]
        emit("dokploy_backup", label(prefix, b.get("database") or "backup", bid), bid)

    # The two list endpoints validate their type against DIFFERENT enums, and
    # querying one with a type it does not accept is an HTTP 400, not an
    # empty list. Guard on each enum rather than discovering the difference
    # as a crash.
    if service_type in SCHEDULE_TYPES:
        emit_schedules(prefix, service_type, service_id)

    if service_type in VOLUME_BACKUP_TYPES:
        for vb in get("volumeBackups.list", id=service_id, volumeBackupType=service_type) or []:
            vid = vb["volumeBackupId"]
            emit("dokploy_volume_backup", label(prefix, vb.get("name") or "volume", vid), vid)


def get(path, **params):
    url = f"{ENDPOINT}/api/{path}"
    if params:
        url += "?" + urllib.parse.urlencode(params)
    req = urllib.request.Request(url, method="GET")
    req.add_header("x-api-key", API_KEY)
    with urllib.request.urlopen(req, timeout=30) as r:
        return json.loads(r.read())


def label(*parts):
    """A stable, valid Terraform identifier."""
    slug = "_".join(re.sub(r"[^a-zA-Z0-9]+", "_", p).strip("_") for p in parts)
    return slug.lower() or "unnamed"


def emit(resource_type, name, ident):
    print(f'import {{\n  to = {resource_type}.{name}\n  id = "{ident}"\n}}\n')


def snake_to_camel(name):
    """`database_password` -> `databasePassword`, matching this API's own
    camelCase JSON field naming (see internal/client/doc.go)."""
    head, *rest = name.split("_")
    return head + "".join(p.capitalize() for p in rest)


def hcl_string(value):
    """A safely quoted HCL string literal for an arbitrary live value.

    HCL string escaping matches JSON for backslash/quote/control characters,
    with one addition: `${` and `%{` introduce template syntax and must be
    doubled to be treated literally. json.dumps handles the former; the
    replace calls handle the latter.
    """
    s = json.dumps(value)
    return s.replace("${", "$${").replace("%{", "%%{")


def parse_imports(imports_path):
    """address -> id, from the `import { to = ...; id = "..." }` blocks this
    same script emits. Deliberately independent of generated.tf's own
    id-bearing comments (`# __generated__ by Terraform from "<id>"`), which
    Terraform omits precisely for resources that fail to generate fully --
    exactly the resources this function exists to help patch."""
    addr_to_id = {}
    pending_addr = None
    with open(imports_path) as f:
        for line in f:
            line = line.strip()
            if line.startswith("to ="):
                pending_addr = line.split("=", 1)[1].strip()
            elif line.startswith("id =") and pending_addr:
                addr_to_id[pending_addr] = line.split("=", 1)[1].strip().strip('"')
                pending_addr = None
    return addr_to_id


_RESOURCE_RE = re.compile(r'^resource\s+"([a-zA-Z0-9_]+)"\s+"([a-zA-Z0-9_]+)"\s*\{')
_SENSITIVE_NULL_RE = re.compile(r'^(\s*)([a-zA-Z0-9_]+)(\s*=\s*)null\s*#\s*sensitive\s*$')
_APP_NAME_RE = re.compile(r'^  app_name\s*=')
_BLOCK_RE = re.compile(r'^  ([a-zA-Z0-9_]+)\s*=\s*\{\s*$')


def patch_sensitive(imports_path, generated_path):
    """Rewrite every `<attr> = null # sensitive` line in generated_path with
    the live value the corresponding `.one` endpoint already returns, and
    drop every `app_name` line, which the provider rejects.

    The secrets are generic by construction: apart from the two record
    layouts noted below, no attribute is named here. It only recognizes the
    textual pattern Terraform's own config generation emits for ANY
    Sensitive attribute it could not populate, and backfills whichever
    attribute that turns out to be from the live record for the enclosing
    resource block (tracked by the most recently seen `resource "TYPE"
    "LABEL" {` line -- generated.tf's blocks never nest a resource inside
    another, so simple line-order tracking is sufficient here). A resource
    type this script doesn't recognize, or a live value that is itself null
    or missing, is left untouched rather than guessed at -- the next
    `terraform plan` surfaces that plainly if it still matters. An EMPTY live
    value is likewise left alone: see the comment at the check below.
    """
    addr_to_id = parse_imports(imports_path)

    with open(generated_path) as f:
        lines = f.readlines()

    current_addr = None
    current_block = None
    one_cache = {}
    patched = 0
    out = []
    for line in lines:
        m = _RESOURCE_RE.match(line)
        if m:
            current_addr = f"{m.group(1)}.{m.group(2)}"
        bm = _BLOCK_RE.match(line)
        if bm or line.startswith("  }"):
            current_block = bm.group(1) if bm else None

        # Terraform writes app_name because it is Optional, but only Dokploy
        # can set it: the provider rejects a configured value.
        if _APP_NAME_RE.match(line):
            continue

        sm = _SENSITIVE_NULL_RE.match(line)
        if sm and current_addr:
            indent, attr, eq = sm.groups()
            resource_type = current_addr.split(".", 1)[0]
            rid = addr_to_id.get(current_addr)
            endpoint = ONE.get(resource_type) or LIST_ONE.get(resource_type)
            if rid and endpoint:
                if current_addr not in one_cache:
                    path, idfield = endpoint
                    try:
                        if resource_type in LIST_ONE:
                            rec = next((r for r in get(path) or []
                                        if isinstance(r, dict) and r.get(idfield) == rid), {})
                        else:
                            rec = get(path, **{idfield: rid})
                        # A notification keeps the channel secret under the
                        # channel name; lift it so the attribute lookup
                        # below finds webhookUrl, botToken, and the rest.
                        if resource_type.endswith("_notification") and isinstance(rec, dict):
                            channel = resource_type[len("dokploy_"):-len("_notification")]
                            rec = {**rec, **(rec.get(channel) or {})}
                        # A compose backup keeps its credentials in
                        # metadata.<databaseType>; compose_database_password
                        # reads composeDatabasePassword.
                        if resource_type == "dokploy_backup" and isinstance(rec, dict):
                            creds = (rec.get("metadata") or {}).get(rec.get("databaseType")) or {}
                            rec = {**rec, **{f"compose{k[0].upper()}{k[1:]}": v
                                             for k, v in creds.items()}}
                        one_cache[current_addr] = rec
                    except Exception as e:                      # noqa: BLE001
                        print(f"    !! {path} failed for {current_addr}: {e}",
                              file=sys.stderr)
                        one_cache[current_addr] = {}
                rec = one_cache[current_addr]
                key = snake_to_camel(attr)
                # application.one stores the preview block flat, as
                # previewBuildSecrets next to buildSecrets.
                if current_block == "preview_deployments":
                    key = snake_to_camel(f"preview_{attr}")
                # An EMPTY live value must be left as null, not written as "".
                #
                # The provider maps both JSON null and "" to a null Terraform
                # value on read (tfutil.StringOrNull), because Dokploy uses
                # them interchangeably for "unset". Writing `attr = ""` into
                # the config therefore produces a permanent `null -> ""` diff
                # that no apply can settle. Only Optional sensitive
                # attributes can reach here with an empty value -- a Required
                # one is never legitimately blank -- and for those, null IS
                # the correct encoding of unset, which is already what
                # Terraform wrote.
                #
                # Found by wave 3's first production round-trip:
                # build_secrets is empty on both live applications, and
                # patching it to "" left two resources permanently diffing.
                if isinstance(rec, dict) and rec.get(key) not in (None, ""):
                    line = (f"{indent}{attr}{eq}{hcl_string(rec[key])} "
                            f"# patched from live read (was unset/sensitive)\n")
                    patched += 1
        out.append(line)

    with open(generated_path, "w") as f:
        f.writelines(out)
    print(f"    patched {patched} sensitive attribute(s) with live values", file=sys.stderr)


def main():
    # Every label includes the resource's own ID. Names alone are not unique:
    # two environments in one project can share a name, and two domains on
    # one application can share a host (live-verified, see
    # .claude/skills/dokploy-api-quirks). A name-only label can therefore
    # collide across two distinct resources, which Terraform rejects as a
    # duplicate `to` address at the very first plan. The ID is the API's own
    # primary key, so appending it guarantees a unique label regardless of
    # what collides on the name/host alone. Applied to every resource type
    # here, not just the two documented collision cases, to keep the naming
    # scheme uniform.
    for project in get("project.all"):
        pid, pname = project["projectId"], project["name"]
        emit("dokploy_project", label(pname, pid), pid)

        for env in get("environment.byProjectId", projectId=pid):
            eid = env["environmentId"]
            emit("dokploy_environment", label(pname, env["name"], eid), eid)

            full = get("environment.one", environmentId=eid)
            for app in full.get("applications") or []:
                aid = app["applicationId"]
                detail = get("application.one", applicationId=aid)
                reason = source_gap(detail)
                if reason:
                    print(f"# skipped {aid}: dokploy_application {label(pname, app['name'], aid)} {reason}")
                    continue
                emit("dokploy_application", label(pname, app["name"], aid), aid)
                for dom in get("domain.byApplicationId", applicationId=aid) or []:
                    emit("dokploy_domain", label(pname, dom["host"], dom["domainId"]), dom["domainId"])

                # The child collections are only reachable through the
                # parent: there is no port.all / redirects.all / security.all,
                # and redirects.create/security.create do not even return the
                # records they make.
                for port in detail.get("ports") or []:
                    emit("dokploy_port", label(pname, app["name"], port["portId"]), port["portId"])
                for red in detail.get("redirects") or []:
                    emit("dokploy_redirect", label(pname, app["name"], red["redirectId"]), red["redirectId"])
                for sec in detail.get("security") or []:
                    emit("dokploy_security", label(pname, app["name"], sec["securityId"]), sec["securityId"])
                # An application has no auto-created data mount, so nothing
                # is skipped here.
                emit_mounts(f"{pname}-{app['name']}", detail, detail.get("mounts"),
                            skip_data_mount=False)
                emit_backup_plane(f"{pname}-{app['name']}", "application", aid, detail)
                emit_patches(f"{pname}-{app['name']}", "application", aid)

            # compose.one embeds its domains, unlike application.one, so no
            # domain.byComposeId call exists or is needed (checked on the
            # rig, v0.30.5, 2026-09-05). A compose service has no
            # auto-created data mount.
            for comp in full.get("compose") or []:
                cid = comp["composeId"]
                detail = get("compose.one", composeId=cid)
                reason = source_gap(detail)
                if reason:
                    print(f"# skipped {cid}: dokploy_compose {label(pname, comp['name'], cid)} {reason}")
                    continue
                emit("dokploy_compose", label(pname, comp["name"], cid), cid)
                for dom in detail.get("domains") or []:
                    emit("dokploy_domain", label(pname, dom["host"], dom["domainId"]), dom["domainId"])
                emit_mounts(f"{pname}-{comp['name']}", detail, detail.get("mounts"),
                            skip_data_mount=False)
                emit_backup_plane(f"{pname}-{comp['name']}", "compose", cid, detail)
                emit_patches(f"{pname}-{comp['name']}", "compose", cid)

            for collection_key, resource_type, id_key in DATABASE_ENGINES:
                for db in full.get(collection_key) or []:
                    emit(resource_type, label(pname, db["name"], db[id_key]), db[id_key])
                    endpoint, param = ONE[resource_type]
                    detail = get(endpoint, **{param: db[id_key]})
                    emit_mounts(f"{pname}-{db['name']}", detail, detail.get("mounts"),
                                skip_data_mount=True)
                    emit_backup_plane(f"{pname}-{db['name']}", collection_key,
                                      db[id_key], detail)

    for dest in get("destination.all") or []:
        did = dest["destinationId"]
        emit("dokploy_destination", label(dest["name"], did), did)

    # Networks are global, like destinations.
    for net in get("network.all") or []:
        nid = net["networkId"]
        emit("dokploy_network", label(net["name"], nid), nid)

    # Vault providers are global too, but the server redacts every config
    # secret on read, so `terraform import` leaves the config block null and
    # the first apply after the import writes a full-body update. An import
    # block here would therefore break dry-run.sh's empty second plan. The
    # record is listed as a comment: import it by hand and supply the config
    # block for its type, as the dokploy_vault_provider import notes say.
    for vp in get("vaultProvider.all") or []:
        vid = vp["vaultProviderId"]
        print(
            f"# not imported: dokploy_vault_provider {label(vp['name'], vid)} "
            f'(id "{vid}", type {vp.get("providerType")}). The server redacts the config '
            f"block, so import it by hand and supply the block for its type."
        )

    # The global records of v0.13, one list endpoint each. dokploy_user is
    # listed as a comment: Dokploy never returns a password, so an imported
    # user has no valid configuration until you add password or password_wo
    # by hand. An API key cannot be imported at all (the key is returned
    # once). Environment variables belong to the target's env, which the
    # target import already carries.
    for key in get("sshKey.all") or []:
        emit("dokploy_ssh_key", label(key["name"], key["sshKeyId"]), key["sshKeyId"])

    for srv in get("server.all") or []:
        emit("dokploy_server", label(srv["name"], srv["serverId"]), srv["serverId"])
        emit_schedules(srv["name"], "server", srv["serverId"])

    # The schedules, the backups and the settings of the Dokploy host. The
    # endpoint ignores the id for this schedule type but requires the key.
    emit_schedules("dokploy_server", "dokploy-server", "dokploy-server")
    for b in (get("user.getBackups") or {}).get("backups") or []:
        emit("dokploy_web_server_backup", label("dokploy_host", b["backupId"]), b["backupId"])
    settings = get("settings.getWebServerSettings")
    emit("dokploy_web_server_settings", label("dokploy_host", settings["id"]), settings["id"])

    for tag in get("tag.all") or []:
        emit("dokploy_tag", label(tag["name"], tag["tagId"]), tag["tagId"])

    # Like a vault provider: the server returns neither the endpoint nor the
    # secrets.
    for tp in get("telemetryProvider.all") or []:
        tid = tp["telemetryProviderId"]
        print(
            f"# not imported: dokploy_telemetry_provider {label(tp['name'], tid)} "
            f'(id "{tid}", type {tp.get("providerType")}). The server returns no endpoint and '
            f"no secret, so import it by hand and supply them."
        )

    for reg in get("registry.all") or []:
        emit("dokploy_registry", label(reg["registryName"], reg["registryId"]), reg["registryId"])

    for cert in get("certificates.all") or []:
        emit("dokploy_certificate", label(cert["name"], cert["certificateId"]), cert["certificateId"])

    # gitProvider.getAll is the one list that shows every provider type.
    # The type-specific id is the import id; the GitHub App has no resource.
    for gp in get("gitProvider.getAll") or []:
        kind = gp.get("providerType")
        if kind == "gitlab" and gp.get("gitlab"):
            gid = gp["gitlab"]["gitlabId"]
            emit("dokploy_gitlab_provider", label(gp["name"], gid), gid)
        elif kind == "bitbucket" and gp.get("bitbucket"):
            bid = gp["bitbucket"]["bitbucketId"]
            emit("dokploy_bitbucket_provider", label(gp["name"], bid), bid)
        elif kind == "gitea" and gp.get("gitea"):
            tid = gp["gitea"]["giteaId"]
            emit("dokploy_gitea_provider", label(gp["name"], tid), tid)
        elif kind == "azure-devops" and gp.get("azureDevops"):
            aid = gp["azureDevops"]["azureDevopsId"]
            print(
                f"# not imported: dokploy_azure_devops_provider {label(gp['name'], aid)} "
                f'(id "{aid}"). Dokploy never returns the token, so import it by hand and '
                f"add personal_access_token or personal_access_token_wo."
            )
        elif kind == "github":
            print(
                f"# not imported: GitHub App {label(gp['name'], gp['gitProviderId'])}. "
                f"Only the dokploy_github_provider data source exists."
            )

    # One resource type per channel: dokploy_<notificationType>_notification.
    for n in get("notification.all") or []:
        nid = n["notificationId"]
        emit(f"dokploy_{n['notificationType']}_notification", label(n["name"], nid), nid)

    for a in get("ai.getAll") or []:
        emit("dokploy_ai", label(a["name"], a["aiId"]), a["aiId"])

    for org in get("organization.all") or []:
        emit("dokploy_organization", label(org["name"], org["id"]), org["id"])

    # The sign-in requirement exists for the active organization only.
    active = get("organization.active")
    emit("dokploy_organization_sign_in_requirement", label(active["name"], active["id"]), active["id"])

    # user.all lists the members of the active organization. The owner has
    # no permission set to manage.
    for member in get("user.all") or []:
        if member.get("role") == "owner":
            continue
        uid = member["userId"]
        who = (member.get("user") or {}).get("email") or uid
        print(
            f"# not imported: dokploy_user {label(who, uid)} (id \"{uid}\"). Dokploy never "
            f"returns a password, so import it by hand and add password or password_wo."
        )
        emit("dokploy_user_permissions", label(who, uid), uid)


def scratch_file(arg):
    """Resolve a --patch-sensitive argument and make sure it is an existing
    file inside dogfood/scratch, the directory dry-run.sh owns. A path that
    resolves anywhere else is a usage error, not a file to read or write."""
    scratch = (Path(__file__).resolve().parent / "scratch").resolve()
    path = Path(arg).resolve()
    if not path.is_relative_to(scratch) or not path.is_file():
        sys.exit(f"{arg}: expected an existing file inside {scratch}")
    return path


if __name__ == "__main__":
    if len(sys.argv) > 1 and sys.argv[1] == "--patch-sensitive":
        # Not reachable via dry-run.sh's own (fixed) invocation; guarded so a
        # manual or future call gets a clear usage error instead of an
        # unhandled IndexError (wave-2 task 9 carry item C18).
        if len(sys.argv) != 4:
            sys.exit("usage: generate_imports.py --patch-sensitive <imports.tf> <generated.tf>")
        patch_sensitive(scratch_file(sys.argv[2]), scratch_file(sys.argv[3]))
    else:
        main()
