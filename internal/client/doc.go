// Package client is a hand-written Dokploy API client.
//
// It is hand-written on purpose, but for a narrower reason than this
// comment used to claim.
//
// The server DOES serve an OpenAPI document. It is not at any
// /api/openapi.json-style route — those 404 even with a valid key, which is
// what the earlier claim ("the running server does not serve that document
// at all") was generalising from. It is served at
//
//	GET /api/trpc/settings.getOpenApiDocument
//
// wrapped in {"result":{"data":{"json": ... }}}. Verified against v0.29.13
// on both the acceptance rig and a production instance, 2026-07-28.
//
// What that document is and is not good for:
//
//   - RESPONSE schemas are useless. Every 200 response is an empty object
//     ({"type":"object","properties":{},"additionalProperties":false}), so
//     response models cannot be generated from it. Hence the hand-written
//     structs in this package.
//   - REQUEST schemas are complete and accurate: per endpoint, the full
//     accepted field list plus which fields are required. census_test.go
//     consumes exactly that, distilled into testdata/endpoint-fields.json,
//     to catch request fields this client fails to model at all — a class
//     of bug that is invisible when reading this package's source, because
//     the evidence of a missing field is the absence of code.
//
// The behaviours that actually cost debugging time (the write dialects
// below, fields present on create but absent on read, records whose names
// look unique but are not) are still not expressible in a schema, and the
// acceptance suite remains the arbiter of record: if a live response
// disagrees with a struct here, fix the struct.
//
// # Write dialects
//
// Dokploy has three mutually incompatible conventions for "this optional
// field is absent from my request". All three were verified against a live
// instance (v0.29.13) on 2026-07-26; the postgres endpoints were
// re-verified and mysql/mariadb/mongo/redis newly probed against the same
// version on 2026-07-27 — every new endpoint matches its sibling in the
// same dialect exactly (see "Database engines" below for the field-shape
// differences that do NOT follow that pattern).
//
//	Dialect A — null-required
//	  Endpoints:  postgres.saveEnvironment, postgres.saveExternalPort,
//	              mysql.saveEnvironment, mysql.saveExternalPort,
//	              mariadb.saveEnvironment, mariadb.saveExternalPort,
//	              mongo.saveEnvironment, mongo.saveExternalPort,
//	              redis.saveEnvironment, redis.saveExternalPort,
//	              application.saveGitProvider, application.saveDockerProvider,
//	              application.saveBuildType, application.saveEnvironment
//	  absent key: HTTP 400, "expected nonoptional, received undefined"
//	  JSON null:  clears the stored value
//
//	Dialect B — silent-keep
//	  Endpoints:  project.update, application.update, postgres.update,
//	              mysql.update, mariadb.update, mongo.update, redis.update,
//	              domain.update
//	  absent key: HTTP 200 and THE OLD VALUE IS KEPT — no error at all
//	  JSON null:  clears the stored value
//
//	Dialect C — string-only
//	  Endpoints:  environment.create, environment.update
//	  absent key: HTTP 200 and the old value is kept
//	  JSON null:  HTTP 400, "expected string, received null"
//	  "":         clears the value, and is what the server then stores
//
// Dialect B is the dangerous one: it fails silently, so the symptom is not an
// error but a Terraform plan that shows the same diff forever.
//
// What this means for the structs in this package:
//
//   - A dialect A or B request field is a pointer WITHOUT `omitempty`, so a
//     nil pointer marshals to an explicit JSON null.
//   - A dialect C request field is a plain string WITHOUT `omitempty`, and
//     the caller converts a null Terraform value to "". A pointer would be
//     wrong: null is rejected outright.
//
// TestRequestStructsNeverOmitMustSendFields in dialect_test.go enforces the
// `omitempty` half of this. Add new request structs to its table.
//
// # domain.create: a fourth shape, deliberately not forced into A/B/C
//
// domain.create does not match any of the three dialects above, because it
// is a CREATE endpoint and none of A/B/C's definitions say anything about
// creating a fresh record — all three describe what an absent key means
// when a stored value already exists to keep or clear. Verified live
// (v0.29.13, 2026-07-27) against a scratch application:
//
//   - Only `host` is required — {"host":"x"} alone returns HTTP 200 with
//     every other field at its zod schema default (path "/", port 3000,
//     https false, certificateType "none", domainType "application", ...).
//   - Any other key, if OMITTED, silently takes that same schema default —
//     never a 400, and there is no old value to fall back to.
//
// An explicit JSON null on every other field was probed individually
// (single-field {"host":"x","<field>":null} calls); the result is NOT
// uniform across fields, so no single rule covers all of them:
//
//	stores a literal null:    path, internalPath, port, customCertResolver,
//	                          customEntrypoint, serviceName, domainType,
//	                          applicationId, composeId
//	coerces to its default    https (-> false), stripPath (-> false),
//	(does NOT store null):    forwardAuthEnabled (-> false)
//	rejected outright (400):  certificateType ("Invalid option: expected
//	                          one of \"letsencrypt\"|\"none\"|\"custom\"" —
//	                          it has no nullable variant in the zod schema)
//
// So domain.create's rule is "absent = schema default" for every field, but
// explicit null is three-way per field: stored verbatim for most, silently
// re-defaulted for the three booleans, and outright rejected for the one
// enum. This has no relationship to dialect A's absent-key 400, dialect B
// (no old value exists yet to keep), or dialect C (which 400s on null
// uniformly). CreateDomainRequest sidesteps the whole question by sending
// every field explicitly with a concrete value or a typed nil pointer on
// every call (see its doc comment in domain.go) rather than ever relying
// on omission or null — there is no bug here, only a gap in this file's
// classification that this paragraph closes.
//
// # Database engines: postgres, mysql, mariadb, mongo, redis
//
// All five expose the same six-endpoint shape (.create, .one, .update,
// .saveEnvironment, .saveExternalPort, .remove) and split across the same
// two dialects: .update is dialect B, .saveEnvironment/.saveExternalPort
// are dialect A. postgres was re-verified and mysql/mariadb/mongo/redis
// newly verified, all against v0.29.13 on 2026-07-27, against scratch
// records in one throwaway project+environment created and deleted through
// the API (full transcripts: wave-2 task-2 report). But the five engines
// are NOT one interchangeable shape underneath — the required/optional
// field SET at .create varies per engine, and none of it is guessable from
// postgres alone:
//
//	Engine    .create requires (besides name, environmentId)  Notable difference from postgres
//	postgres  databaseName, databaseUser, databasePassword     (baseline)
//	mysql     databaseName, databaseUser, databasePassword     + databaseRootPassword: optional at
//	                                                            create — server generates a random
//	                                                            value if omitted, never blank
//	mariadb   databaseName, databaseUser, databasePassword     same databaseRootPassword behavior as
//	                                                            mysql
//	mongo     databaseUser, databasePassword                   NO databaseName field exists at all;
//	                                                            + replicaSets (bool, defaults false)
//	redis     databasePassword                                 NO databaseUser, NO databaseName, NO
//	                                                            databaseRootPassword; redis.one's
//	                                                            response also omits the `backups`
//	                                                            array the other four all return (even
//	                                                            if empty)
//
// A "generic engine" abstraction that assumes every engine has
// {databaseName, databaseUser, databasePassword} will compile and then 400
// live on mongo (no databaseName) and redis (no databaseUser, no
// databaseName). The per-engine field set must be modelled explicitly, not
// derived from postgres by analogy.
//
// mysql.update/mariadb.update are dialect B overall (see the list above),
// but databaseRootPassword is a DIALECT C EXCEPTION within that same
// endpoint, not dialect B — verified live on isolated single-field calls
// against both engines: an absent databaseRootPassword key keeps the old
// value (200, matching dialect B), but an explicit JSON null is REJECTED
// ("expected string, received null", HTTP 400 — dialect A/B would accept
// and clear it), and only an explicit "" is accepted and stored, clearing
// the field. A struct that treats every dialect-B endpoint's fields
// uniformly (pointer, no omitempty, null clears) will 400 live the first
// time it tries to clear databaseRootPassword with null instead of "".
//
// The default dockerImage a bare .create picks is not always a real,
// pullable image tag:
//
//	postgres  postgres:18   real tag, pulls fine
//	mysql     mysql:8       real tag, pulls fine
//	mariadb   mariadb:6     DOES NOT EXIST on Docker Hub
//	mongo     mongo:15      DOES NOT EXIST on Docker Hub
//	redis     redis:8       real tag, pulls fine
//
// This is invisible until something makes the server actually attempt a
// (re)deploy. Verified live: mariadb.saveExternalPort and
// mongo.saveExternalPort, called against a record still on its default
// image, both return HTTP 500 "Error on deploy ...Error: Error response
// from daemon: manifest for mariadb:6 (or mongo:15) not found: manifest
// unknown: manifest unknown". The identical call against a record created
// with an explicit valid dockerImage (mariadb:11.4, mongo:7) succeeds for
// both engines, AND the full dialect-A round trip was completed on those
// valid-image records — set externalPort to a concrete value (200, value
// persisted), then set it to null (200, mariadb.one/mongo.one report
// externalPort: null) — so saveExternalPort's dialect-A classification for
// mariadb and mongo is fully proven, not just the absent-key-400 half.
// Plain .create and .update never trigger a deploy and succeed regardless
// of the image; .saveEnvironment against the same broken-image records
// also succeeded (HTTP 200) — in this version only saveExternalPort
// synchronously attempts a redeploy. A real .deploy call was subsequently
// probed too (wave-2 task 10, live, v0.29.13, 2026-07-27, against fresh
// scratch records left on their bare default image): mariadb.deploy and
// mongo.deploy both return the identical HTTP 500 "Error on deploy
// ...Error: Error response from daemon: manifest for mariadb:6 (or
// mongo:15) not found: manifest unknown: manifest unknown" as
// saveExternalPort. Tasks building the mariadb/mongo resources and their
// acceptance tests must not rely on the server's default image: a
// bare-default mariadb or mongo instance will 500 the moment anything
// calls saveExternalPort OR .deploy against it.
//
// # libsql: a sixth engine that does NOT fit the five-engine shape
//
// Probed live against the rig (v0.29.13, 2026-07-29, wave-5a task 3). LibSQL
// is a Dokploy service type alongside the five engines above, and the mount /
// backup / volumeBackups / schedule routers all already carry a libsqlId
// parent column for it. It has databaseUser, databasePassword and
// libsql.saveEnvironment, so it IS a database engine in Dokploy's sense - but
// three findings put it outside the shared Kind abstraction in
// internal/resources/database, and each of them was invisible from the five
// engines above:
//
//	Finding                                       Consequence
//	libsql.create returns literal `true`, not     createAndLocate is required, keyed on the
//	the record (the five engines all return       environment's libsql slice. Same shape as
//	the created record)                           backup.create, which returns literal null.
//	THREE external ports, not one:                Kind models ONE external_port, and
//	libsql.saveExternalPorts (PLURAL) carries     KindClient.SaveExternalPort takes a single
//	externalPort, externalAdminPort and           *int64. Modelling only externalPort would
//	externalGRPCPort                              leave two server-accepted fields silently
//	                                              unmanaged.
//	.create requires sqldNode (string),           Kind.CredentialAttrs is the only per-engine
//	sqldPrimaryUrl (string|null) and              schema hook, and CredentialAttr.
//	enableNamespaces (bool) on EVERY call         schemaAttribute() hardcodes
//	(it is dialect A - see below)                 schema.StringAttribute, so a bool cannot be
//	                                              expressed at all, and the two sqld fields
//	                                              are not credentials.
//
// Dialects, which also differ from the five:
//
//   - libsql.create is DIALECT A for ten of its eleven fields: name, appName,
//     environmentId, description, databaseUser, databasePassword, sqldNode,
//     sqldPrimaryUrl, serverId, enableNamespaces. dockerImage is the
//     exception, and is NOT dialect A - see CreateLibsqlRequest in libsql.go
//     for the third dialect it needs: the key may be omitted (the server
//     then applies its own default), but an explicit null 400s all the
//     same. (Corrected wave 5c task 2; the wave-5a probe that first wrote
//     this section had not yet isolated dockerImage's own behaviour from
//     the other ten fields.)
//   - libsql.update is DIALECT B, like the other five: a partial body is
//     accepted, an omitted key keeps the stored value, an explicit null
//     clears. It also returns literal `true` rather than the record.
//   - libsql.saveExternalPorts is DIALECT B, where every other engine's
//     saveExternalPort is dialect A. An omitted port key KEEPS its stored
//     value (verified: setting all three, then sending only externalPort,
//     left externalAdminPort and externalGRPCPort untouched). An explicit
//     null on one key clears that one.
//   - libsql.saveExternalPorts additionally carries a CROSS-FIELD
//     REFINEMENT: sending all three keys as explicit null 400s with
//     "Either externalPort, externalGRPCPort or externalAdminPort must be
//     provided." Two explicit nulls in one request ARE accepted (corrected
//     wave 5c task 2; the wave-5a probe had tried only one-null-at-a-time
//     and three-nulls-together, and inferred a stricter rule than the
//     server actually enforces). So a full clear needs TWO calls, not
//     three: SaveLibsqlExternalPorts in libsql.go splits it two-then-one.
//
// libsql.one reports not-found as HTTP 404 with "Libsql not found" - the
// ordinary shape, NOT port.one's 400 anomaly.
//
// A working create body, for reference (dockerImage must be a tag that
// actually pulls; the ghcr.io tag below was used for this probe):
//
//	{"name":"x","appName":"x-1","environmentId":"<env>","description":null,
//	 "databaseUser":"libsql","databasePassword":"<pw>","sqldNode":"primary",
//	 "sqldPrimaryUrl":null,"serverId":null,"enableNamespaces":false,
//	 "dockerImage":"ghcr.io/tursodatabase/libsql-server:latest"}
//
// # compose: the findings wave 5b is planned from
//
// Probed live against the rig (v0.29.13, 2026-07-29, wave-5a task 6). No
// compose code exists yet: the wave-5 spec forbids writing the struct before
// this table does, because waves 3 and 4 both found things at this stage
// that would have forced a redesign afterwards.
//
//	#  Question                              Answer                                    Consequence
//	1  Does compose.create return the        YES - the full record, flat, no            No createAndLocate. Unlike
//	   record, or null like backup.create?   envelope.                                  libsql (returns `true`) and
//	                                                                                    backup (returns null).
//	2  composeType / sourceType enums?       composeType: docker-compose | stack.       Both are closed enums and
//	                                         sourceType: git | github | gitlab |        belong in schema validators.
//	                                         bitbucket | gitea | raw.
//	3  What does compose.update require,     Only composeId. A partial body is          DIALECT B, same as
//	   and does it 400 on a partial body?    accepted; an omitted key KEEPS the         application/project/domain
//	                                         stored value, an explicit null clears.     .update. Every managed field
//	                                         It returns the record.                     must be sent on every call.
//	4  Does compose.one 404 or 400 on a      404, "Compose not found".                  Ordinary shape. NOT port.one's
//	   missing id?                                                                      400 anomaly.
//	5  How is composeFile stored for the     As a literal "" - never null, never        composeFile MUST read through
//	   non-raw source types?                 absent. It holds the YAML only when        tfutil.StringOrNull. This is a
//	                                         sourceType is raw.                         "" the server produces on a
//	                                                                                    FRESH API-CREATED record, not
//	                                                                                    only a UI-cleared one.
//	6  Does compose carry application's      NO. There is no replicas, no               Compose is NOT application with
//	   operational attributes?               memoryLimit/memoryReservation, no          a different source block. Do
//	                                         cpuLimit/cpuReservation and no             not reuse application's
//	                                         *Swarm block at all. Its own set is        operational attribute set by
//	                                         autoDeploy, triggerType, watchPaths,       analogy.
//	                                         enableSubmodules, isolatedDeployment,
//	                                         isolatedDeploymentsVolume, randomize,
//	                                         suffix, command, composePath,
//	                                         composeStatus.
//	7  Domain attached to a compose          null. Never "".                            Settles the ComposeID/
//	   service: what is applicationId?                                                  ApplicationID exemption in
//	                                                                                    tfutil's stringornull guard,
//	                                                                                    in both directions.
//
// compose.update's dialect is B at the endpoint level, but the FIELDS split
// three ways, and a single request struct has to honour all three. Probed
// live field by field (v0.29.13, 2026-07-29) by setting every field away
// from its default and then issuing an explicit null per field:
//
//	Group                        Fields                                    Struct shape
//	Dialect C - "" clears, an     command, suffix, composeFile              plain string, no omitempty.
//	explicit null is a 400                                                 Caller maps a Terraform null
//	                                                                       to "", and Read maps both ""
//	                                                                       and null back to null.
//	Min-length 1 - NEITHER null   name, composePath                         plain string, no omitempty,
//	nor "" is accepted; both                                               but the caller must never
//	400 ("Too small: expected                                              produce "". name is Required
//	string to have >=1                                                     on the resource; composePath
//	characters")                                                           is Optional+Computed with a
//	                                                                       default matching the server's
//	                                                                       ./docker-compose.yml, because
//	                                                                       it can never be cleared.
//	Closed enums - null is a      sourceType (git|github|gitlab|            plain string, no omitempty.
//	400 naming the options        bitbucket|gitea|raw),                     Always send a valid option.
//	                              composeType (docker-compose|stack)
//	Nullable - an explicit null   description, env, repository, owner,      pointer, no omitempty. A nil
//	is accepted and CLEARS        branch, githubId, customGitUrl,           marshals to explicit null.
//	                              customGitBranch, customGitSSHKeyId,
//	                              triggerType, autoDeploy, enableSubmodules,
//	                              randomize, isolatedDeployment,
//	                              isolatedDeploymentsVolume, watchPaths
//
// `command` is a deploy-command SUBSTITUTE, not an addition. Dokploy runs it
// in place of `docker compose up`, so a compose service that deploys cleanly
// moves straight to composeStatus "error" the moment command is set to
// anything that is not itself a working deploy command (verified live,
// v0.29.13, 2026-07-29, with command="echo hi" on an otherwise-working
// nginx:alpine stack). Acceptance fixtures that set it must not also deploy.
//
// The min-length group is the trap of the three: "" reads as the obvious way
// to clear a dialect C string, and for command/suffix/composeFile it is - but
// composePath and name reject it. A resource that treated all five alike 400s
// on its very first apply, which is exactly how this row was found.
//
// Two consequences worth stating outright:
//
//   - triggerType, autoDeploy and watchPaths are genuinely NULLABLE columns,
//     not merely defaulted. A bare create gives "push" and true, but an
//     explicit null stores null, and compose.one then reports null. Model
//     them as pointers; a bare bool would read a null record back as false.
//   - enableSubmodules, randomize, isolatedDeployment and
//     isolatedDeploymentsVolume are the opposite: their columns are NOT
//     NULL, and an explicit null is ACCEPTED and then silently COERCED to
//     false. Verified by setting all four true, sending null for each, and
//     reading back false. The accepted-null makes them look nullable from
//     the write side alone - only reading the record back distinguishes the
//     two groups, and getting it wrong produces a `false -> null` diff that
//     no apply can settle.
//   - compose.update has NO write-through-on-absent trap. Verified by
//     setting sourceType, composeType, composePath, triggerType, autoDeploy,
//     randomize, isolatedDeployment, isolatedDeploymentsVolume,
//     enableSubmodules, suffix, command, watchPaths and composeFile all away
//     from their defaults, then issuing an update carrying only composeId
//     and name: EVERY one survived unchanged. This is the opposite of
//     application.saveGithubProvider, whose triggerType is written from its
//     zod default whether or not the request carries it. Compose needs no
//     equivalent always-send guard for that reason - though every field the
//     resource MANAGES must still be sent on every call, or it can never be
//     cleared.
//
// One more asymmetry, and it shapes the resource: compose.create accepts only
// SEVEN fields (appName, composeFile, composeType, description, environmentId,
// name, serverId) of which just name and environmentId are required, while
// compose.update accepts FORTY-FIVE. Everything else - the whole source block,
// autoDeploy, triggerType, watchPaths, composePath, the isolation flags - is
// unreachable at create and must be set by a follow-up update, exactly as
// dokploy_application already does. Server defaults on a bare create: sourceType
// github, composeType docker-compose, composePath "./docker-compose.yml",
// autoDeploy true, triggerType push, command "", suffix "", composeFile "".
//
// # Service child resources: mounts, port, redirects, security
//
// All probed live against the rig (v0.29.13, 2026-07-28, wave-3 task 2)
// against a scratch project holding one application and one postgres. Full
// transcripts in the task report.
//
// ## mounts — dialect B, and a corrupting update path
//
//	mounts.create   requires only type ("bind"|"volume"|"file"), mountPath,
//	                serviceId (+ serviceType). Everything else is optional.
//	mounts.update   dialect B: an absent key keeps the old value (HTTP 200),
//	                an explicit null clears it.
//	mounts.remove   { mountId }
//
// Two traps, neither guessable:
//
// 1. THE SUBTYPE FIELDS ARE NOT SERVER-ENFORCED. A type="bind" mount with
// no hostPath is accepted (200, hostPath null); so is type="volume" with no
// volumeName. The server validates only the enum and mountPath. Any
// per-subtype required-field rule is therefore PROVIDER policy, enforced at
// plan time, not a server contract being mirrored — say so in the schema
// descriptions rather than implying the server would reject it.
//
// 2. mounts.update NEVER CLEARS THE OTHER PARENT COLUMNS, so retargeting a
// mount through it corrupts the record. Verified step by step on one mount
// created against an application:
//
//	after update {serviceId:<pg>, serviceType:"postgres"}
//	  -> serviceType="postgres" BUT applicationId still set, postgresId null
//	after update {postgresId:<pg>}
//	  -> postgresId set AND applicationId STILL SET — two parents at once
//
// The create/update field asymmetry is real (create takes serviceId +
// serviceType; update takes per-type columns applicationId, postgresId,
// mysqlId, mariadbId, mongoId, redisId, libsqlId, composeId), but the fix
// is not to model update's columns: it is to make the parent attributes
// RequiresReplace so update is never asked to retarget anything.
//
// 3. DATABASE ENGINES AUTO-CREATE A MOUNT NOBODY ASKED FOR. A freshly
// created postgres already owns a volume mount
// (volumeName "postgres-<appName>-data", mountPath
// "/var/lib/postgresql/18/docker") the moment .create returns. It is a
// perfectly ordinary mount — mounts.remove deletes it (200) — but nothing
// in Terraform asked for it, so anything that ENUMERATES a service's mounts
// (dogfood/generate_imports.py, an import sweep) will surface a
// server-owned object as if it were user configuration. Handle it there
// deliberately; do not let it be discovered during a migration.
//
// 4. type="file" mounts have filesystem side effects: mounts.create writes
// under /etc/dokploy/applications/<appName>/files, and a second file mount
// whose directory already exists fails with HTTP 400
// "EEXIST: file already exists, mkdir ...". Creation is not idempotent and
// not order-independent.
//
// ## port, redirects, security — dialect A, uniform where it matters
//
//	<router>.create   port: applicationId, publishedPort, targetPort,
//	                        protocol, publishMode
//	                  redirects: applicationId, regex, replacement, permanent
//	                  security: applicationId, username, password
//	<router>.update   DIALECT A — the full field set is required. A body of
//	                  {<id>} alone is HTTP 400 for all three, naming every
//	                  missing field. There is no partial update.
//	<router>.delete   NOTE the verb: .delete, not .remove (mounts uses
//	                  .remove). Takes { portId | redirectId | securityId }.
//
// Uniform: one parent (applicationId only), flat records, dialect A update,
// .delete. That is enough to justify one resource-layer engine.
//
// NOT uniform — the response envelopes, which is a client-layer problem and
// must stay visible per router:
//
//	port.create        returns the created record  { portId, ... }
//	redirects.create   returns literal `true`
//	security.create    returns literal `true`
//	port.update        returns the record
//	redirects.update   returns the record
//	security.update    returns literal `null`
//
// So for redirects and security THE CREATED ID IS NOT IN THE CREATE
// RESPONSE. It has to be recovered from application.one's embedded
// `redirects` / `security` array afterwards. Those arrays are also the only
// list endpoints: there is no redirects.all / security.all.
//
// security.password is returned in CLEARTEXT by both security.one and
// application.one. Mark it Sensitive in the schema and never log it.
//
// ## port.one reports "not found" as HTTP 400, alone in this API
//
// Probed live (v0.29.13, 2026-07-28) with a nonexistent id:
//
//	port.one          400  "Port not found"      <- the odd one out
//	redirects.one     404  "Redirect not found"
//	security.one      404  "Security not found"
//	mounts.one        404  "Mount not found"
//	application.one   404  "Application not found"
//	domain.one        404  "Domain not found"
//
// This matters beyond tidiness: a resource Read only removes itself from
// state on ErrNotFound, which the transport derives from a 404. Unmapped, a
// port deleted through the Dokploy UI would fail the next apply outright
// instead of being reconciled as drift. GetPort translates that single
// endpoint's 400-with-"not found"; the generic transport still treats 400 as
// a real error everywhere else, and GetPort keeps non-not-found 400s (zod
// validation failures) as errors so a bad request can never masquerade as a
// deleted record.
//
// # application.saveGithubProvider: triggerType, and a 500 that is really a 404
//
// Probed live, wave-3 task 2. saveGithubProvider VALIDATES a bogus githubId
// only at the database layer: an unknown value returns HTTP 500 with a
// "Failed query: update \"application\" set ..." body, not a 400 and not a
// 404. Any probe of this endpoint on a rig with no GitHub provider
// configured therefore fails for FK reasons and proves nothing about field
// semantics — use saveGitProvider (no foreign key) to learn the shared
// watchPaths/enableSubmodules behaviour, as this file's findings below did.
//
// The 500 body is still evidence: it echoes the SQL SET list, which names
// exactly the columns the endpoint writes for that request. That is how the
// following was established without a working githubId.
//
//	triggerType   enum "push"|"tag". The OpenAPI document marks it REQUIRED,
//	              but the server accepts a request without it (validation
//	              passes; the failure is the FK 500), and the SET list still
//	              contains triggerType — i.e. a zod default is applied and
//	              WRITTEN. Omitting it does not preserve the stored value; it
//	              overwrites it with the default. Model it explicitly.
//
// # The blind-field findings, corrected by live evidence
//
// Wave 3's spec predicted eight blind fields behaving alike. They do not.
// Probed individually (saveGitProvider for the shared git fields):
//
//	watchPaths        REQUIRED on saveGitProvider — omitting it is HTTP 400,
//	                  not a silent keep. The client sends it as an explicit
//	                  null on every call, which CLEARS it. This is a real,
//	                  reproducible wipe.
//	buildSecrets      saveEnvironment, sent as a hardcoded nil. Confirmed
//	                  wipe: set to "S=secret", then one ordinary apply-shaped
//	                  call returns it to null.
//	createEnvFile     saveEnvironment, sent as a hardcoded true. Confirmed
//	                  overwrite: set to false, one apply-shaped call returns
//	                  it to true.
//	enableSubmodules  optional, and NOT written when omitted — the SET list
//	                  does not contain it. The current client does not wipe
//	                  it; the field is merely unmanageable.
//	isStaticSpa       same: set to true, then a saveBuildType call omitting
//	                  it leaves it true. Unmanageable, not wiped.
//	triggerType       overwritten with the zod default, as above.
//
// So the honest split is three wipes (watchPaths, buildSecrets,
// createEnvFile), one silent default-overwrite (triggerType), and two
// merely-missing attributes (enableSubmodules, isStaticSpa). All six still
// need schema attributes — an attribute the user cannot set is a real gap —
// but only the first four are data loss, and the CHANGELOG should say so
// precisely rather than claiming eight wipes.
// # The backup plane: backup, volumeBackups, schedule
//
// Probed live against the rig (v0.29.13, 2026-07-28, wave-4 task 1).
//
// ## Dialects
//
//	backup.update         DIALECT A. A partial body 400s; every required key
//	                      is transmitted on every call. An explicit null
//	                      CLEARS serviceName, keepLatestCount and enabled.
//	volumeBackups.update  same shape: full field set required.
//	schedule.update       same shape: full field set required.
//
// ## backup.create returns NOTHING
//
// Not the record, not `true` — a literal JSON null with HTTP 200. The
// created id exists only inside the parent's embedded `backups` array
// (postgres.one, mysql.one, ...). There is no backup.all. So creating one
// requires the same locate-by-diff dance as redirects/security (see
// appchild.go's createAndLocate), keyed on the DATABASE parent rather than
// an application.
//
// schedule.create and volumeBackups.create DO return their records; only
// backup needs it.
//
// ## backup.update cannot retarget, but will happily corrupt
//
// backup.update accepts databaseType and carries NO parent field at all.
// Verified: sending {databaseType:"mysql", mysqlId:<id>} against a backup
// created on a postgres returned 200 and left databaseType="mysql",
// mysqlId=null, postgresId STILL SET — a record claiming to be a MySQL
// backup while pointing at a Postgres. Nothing rejects it and nothing
// repairs it.
//
// Hence dokploy_backup derives databaseType from its parent instead of
// exposing it, and marks both RequiresReplace. Same conclusion as
// mounts.update, reached by a different route.
//
// ## includeEncryptionKey: create says true, update says false
//
// The nastiest of the three. On backup.create the field defaults to TRUE.
// On backup.update, omitting the key OR sending an explicit null both store
// FALSE. So any update that does not send it silently turns encryption-key
// inclusion off, on a record that was created with it on.
//
// This is the wave-3 blind-field shape exactly, and the census
// (census_test.go) is what keeps it caught: the field must be modelled and
// always transmitted, never omitted.
//
// ## enabled is optional at create and REQUIRED at update
//
//	create without enabled  -> 200, stored null
//	create enabled=true     -> 200, stored true
//	create enabled=false    -> 200, stored false
//	update without enabled  -> 400 "expected nonoptional, received undefined"
//
// So a backup created through the API alone sits at null, which is neither
// on nor off, and the very next update is forced to pick one. The provider
// gives `enabled` a default of true and always sends it: a backup declared
// in configuration that silently never runs is a worse failure than one that
// runs when you did not ask.
//
// ## Enums, recovered from zod errors
//
//	backup.databaseType         postgres|mariadb|mysql|mongo|web-server|libsql
//	                            NOTE: no redis. Dokploy has no logical dump
//	                            for it.
//	volumeBackups.serviceType   application|postgres|mysql|mariadb|mongo|
//	                            redis|compose|libsql
//	                            NOTE: redis IS here. Volume snapshots work
//	                            where logical dumps do not.
//	schedule.scheduleType       application|compose|server|dokploy-server
//	schedule.shellType          bash|sh
//
// ## Listing needs a parent; there is no global list
//
//	schedule.list       requires id + scheduleType
//	volumeBackups.list  requires id + volumeBackupType
//	backup              has no list endpoint at all
//
// Discovery therefore goes through the parent record's embedded array, the
// same way ports/redirects/security already do.
//
// ## Not-found status
//
// backup.one, schedule.one and volumeBackups.one all return a proper 404
// for a missing id. No repeat of port.one's 400 (see above).
//
// # libsql, wave 5c: sqldNode, the two-call port clear, and deploy timing
//
// internal/client/libsql.go is wave 5c task 2. It builds on the wave-5a
// findings above, corrects the two of them that later probing overturned
// (see the inline corrections in the "libsql: a sixth engine" section), and
// adds the following, all probed live against the rig (v0.29.13, 2026-08-11):
//
//   - sqldNode is a closed enum: primary | replica. A value outside that set
//     400s naming both options.
//   - sqldPrimaryUrl is REQUIRED when sqldNode is "replica" - a replica
//     created with sqldPrimaryUrl null 400s. A primary accepts null there,
//     which is the normal case (a primary has no upstream to point at). The
//     reverse also holds, confirmed live only in wave 5c task 6 (v0.29.13,
//     2026-08-12 - task 5's report had flagged this direction as an
//     unverified claim, not yet probed): a NON-null sqldPrimaryUrl on a
//     sqldNode that is not "replica" 400s too, with "sqldPrimaryUrl should
//     not be provided when sqldNode is not 'replica'". So the field is
//     genuinely tied to sqldNode in both directions, not just the
//     required-for-replica direction. dokploy_libsql's ValidateConfig
//     (resource.go) catches both directions at plan time now, mirroring
//     each other: a null sqld_node counts as the non-replica branch here,
//     since the schema Default turns it into "primary" before Create ever
//     runs.
//   - A replica rejects libsql.saveExternalPorts OUTRIGHT, regardless of
//     payload - even a single-port, otherwise well-formed request 400s. Only
//     a primary's ports are reachable through that endpoint. Task 5's schema
//     must not offer external ports as configurable on a replica.
//   - The three-null rejection on saveExternalPorts (see the correction
//     above) is SYNTACTIC, not stateful: it fires from the request shape
//     alone and does not consult whether the ports are already null. A
//     libsql created bare (all three ports already unset) still 400s if
//     asked to null all three in one call. SaveLibsqlExternalPorts in
//     libsql.go handles this by splitting a full clear into two calls
//     regardless of the ports' prior state, rather than trying to predict
//     the rejection from what is already stored.
//   - The server's working default image, confirmed by a bare create that
//     omits dockerImage entirely: ghcr.io/tursodatabase/libsql-server:v0.24.32.
//     This is the same tag pinned in the wave-5a working-create-body example
//     above, now confirmed to be the actual server default rather than just
//     a tag known to pull.
//   - libsql.update was verified to genuinely mutate databaseUser,
//     databasePassword, enableNamespaces and sqldNode, each checked with a
//     value-set then a libsql.one read-back. This is unlike redis, whose
//     databaseRootPassword libsql.update-style calls silently strip - libsql
//     has no such trap on these four fields.
//   - libsql.update accepts sqldNode: "replica" even while external ports
//     are still set server-side - it does not cross-validate the two. Task
//     5's review round found this the hard way: an early Update called
//     UpdateLibsql (the flip) before syncPorts, and the flip itself always
//     SUCCEEDED; only the follow-up saveExternalPorts call - the one meant
//     to clear the now-stale ports - 400'd, because a replica rejects that
//     endpoint outright (the bullet above). Had libsql.update itself
//     rejected the flip while ports remained set, the bug would have
//     surfaced at that call instead, not at the port-clear call after it.
//     This is why resource.go's Update clears ports BEFORE flipping
//     sqldNode to "replica" (the becomingReplica branch), rather than
//     relying on the server to refuse an inconsistent combination: nothing
//     stops the server from storing sqldNode="replica" with a stale port
//     still on the record if the provider does not clear it first.
//
// ## The appName blocker: required, and always server-suffixed
//
// Wave 5c task 6's acceptance run stopped at the first libsql.create for
// every one of its five new tests, all with the same 400. Isolated and
// probed live against the same rig (v0.29.13, 2026-08-12), against a
// scratch project cleaned up immediately after:
//
//	POST /libsql.create   (appName key OMITTED entirely)
//	-> 400 {"fieldErrors":{"appName":["Invalid input: expected nonoptional,
//	        received undefined"]}}
//
//	POST /libsql.create   (appName: "")
//	-> 400 {"fieldErrors":{"appName":["Too small: expected string to have
//	        >=1 characters"]}}
//
//	POST /libsql.create   (appName: "probe6-fix")
//	-> 200 true
//	GET  /libsql.one?libsqlId=<id>
//	-> {"appName":"probe6-fix-b8aed6", ...}
//
// So appName is genuinely dialect A - a required, non-empty string, exactly
// as this section's opening list already classified it - and
// CreateLibsqlRequest's `omitempty` on that field (internal/client/
// libsql.go) was the bug: app_name is Optional+Computed with no Default, so
// a config that omits it plans an unknown value, ValueString() on an
// unknown value reads "", and omitempty then dropped the key the server
// requires.
//
// The THIRD line above is the reason the fix is not simply "always send
// app_name": the server appends its own random suffix to whatever appName
// it receives, even a caller-supplied literal like "probe6-fix" above -
// the same behavior already documented for postgres's app_name
// (internal/resources/database/optional_computed_acc_test.go) and observed
// again independently during task 6's own diagnosis
// ("probe-libsql-app" stored back as "probe-libsql-app-jaaysi"). A second
// create with the same literal appName was not probed - it did not need to
// be, since the suffix behavior alone already rules out a config-supplied
// value ever converging. A Terraform config that set app_name to a literal
// would plan a value the server can never actually store, which fails
// apply with "Provider produced inconsistent result after apply" instead
// of the create-time 400 above - a different, equally fatal error. So
// app_name is Computed-only in the schema (resource.go), never Optional:
// expandCreate (model.go) seeds the wire value from name, and the server's
// suffix is what makes the result unique; UseStateForUnknown then pins
// whatever the server actually returns.
//
// Issue #39 (2026-09-07, provider v1.0.0, Dokploy v0.30.5): a user set
// app_name on dokploy_compose, hit the inconsistent-result failure above,
// and the resource stayed tainted. compose, application, and the six
// engines still carried app_name as Optional+Computed, and no acceptance
// test ever set it. v1.0.1 keeps the attribute shape (a removal is a v2
// change) but rejects a configured value at plan time with
// tfutil.ServerGeneratedAppName, and seeds the create request with name as
// libsql already did, so a generated app name reads "<name>-<suffix>"
// instead of Dokploy's faker phrase ("compose-<verb>-<adjective>-<noun>-
// <id>", generateAppName in the same utils.ts). No rename path exists
// either: compose.update and application.update drop appName
// (`const { appName, ...rest } = ...` in services/compose.ts and
// services/application.ts).
//
// v1.1.0 (#41) adds app_name_prefix on the eight resources that seed
// appName: the create request sends the prefix when the plan has one, else
// name (tfutil.AppNameSeed), and every read derives the state value from the
// stored app name by stripping one trailing "-<six characters>"
// (tfutil.AppNamePrefix). The validator allows only what cleanAppName keeps
// (lowercase, no spaces), so a configured prefix equals the derived one and
// an import shows no diff.
//
// ## libsql.deploy is synchronous, like postgres.deploy
//
// Task 5 needs fetchStatus to poll applicationStatus with no
// deployment-history gate, the same pattern the five engines already use -
// and that pattern is only safe if the POST does not return before the
// deploy is actually done. Confirmed rather than assumed: against a scratch
// libsql on its bare default image, a timed libsql.deploy call took 1.124s
// wall-clock, and the very next libsql.one read reported
// applicationStatus="done" - not "running", not "idle". No polling loop is
// needed for libsql, matching postgres and unlike a hypothetical async
// engine where fetchStatus would have to guard against reading a stale
// terminal status. Verdict: DONE, the no-gate fetchStatus design holds.
//
// # v0.30.0 fields (probed 2026-08-19)
//
// Wave 6a task 1 probed the acceptance rig at v0.30.2, the installer's
// current v0.30.x build. The probe used one scratch project, its default
// environment, one application, one compose service, one postgres
// instance, one network, and one domain, plus two throwaway
// project+compose pairs and one throwaway project+postgres pair for
// follow-up null-coercion checks. Task 1 created and deleted every record
// through the API. The wave-6a task-1 report holds the full transcripts.
//
// ## env stays plaintext
//
// application.saveEnvironment stored `env: "FOO=bar"`. application.one
// then read back `env: "FOO=bar"`, the exact value, with no encryption
// and no redaction. This result matches the read-only production check
// on server.vnly.io (2026-08-19) and confirms spec §2.3's plaintext
// assumption for v0.30.
//
// ## compose createEnvFile: a new field, and not dialect A
//
// createEnvFile now exists on three compose endpoints: compose.create,
// compose.saveEnvironment, and compose.update. Application already has
// createEnvFile on the same three endpoints, but compose follows a
// different dialect:
//
//	compose.create             default on a bare create: true (matches
//	                           application's default)
//	compose.saveEnvironment    absent key: silent-keep (HTTP 200, the old
//	                           value stays). Explicit null: HTTP 200,
//	                           COERCES to false. The server never rejects
//	                           it.
//	compose.update             same rule as saveEnvironment: an absent key
//	                           keeps the old value, and an explicit null
//	                           coerces to false. Task 1 verified the
//	                           coercion on a fresh compose whose stored
//	                           value was true: true, then null, then
//	                           false - so it is a genuine coercion, not an
//	                           artifact of an already-false value.
//
// application.saveEnvironment is dialect A for createEnvFile (see "Write
// dialects" above): an absent key 400s. compose.saveEnvironment and
// compose.update are not dialect A for this field. Both keep the old
// value on an absent key instead. Model CreateEnvFile on the compose
// request structs as a plain *bool with no omitempty. Give the resource a
// Default of true, to match the server's fresh-create default. Never
// send an unintended null: the server will not reject it, it will turn
// the value off without a warning.
//
// ## networkIds and detachDokployNetwork: new on application and postgres
//
// application.create and postgres.create both now return `networkIds:
// []` and `detachDokployNetwork: false` on a bare create, with neither
// key in the request. This matches the read-only production probe on
// server.vnly.io (2026-08-19). Compose has no top-level networkIds; it
// groups network attachments per service instead (see serviceNetworks
// below).
//
// application.update and postgres.update take the same two fields and
// match each other exactly:
//
//	Request                                        Read-back
//	networkIds:["NET"],                            networkIds ["NET"],
//	  detachDokployNetwork:true                       detachDokployNetwork
//	                                                   true
//	networkIds:null,                               networkIds null (NOT
//	  detachDokployNetwork:false                      []), detachDokployNetwork
//	                                                   false
//	update with only the id and name                networkIds and
//	  (no networkIds or detach key at all)            detachDokployNetwork
//	                                                   SURVIVE unchanged -
//	                                                   dialect B
//
// Two results do not match the brief's prediction:
//
//   - The fresh-create default is `[]`. An explicit `null` clears the
//     field to a literal JSON `null`, never back to `[]`. A Read that
//     maps both shapes to the same Terraform value works. A Read that
//     treats "empty" as always meaning `[]` will show a diff on every
//     plan after the first explicit clear.
//   - detachDokployNetwork:null does not 400. It returns HTTP 200 and
//     coerces the stored value to false, even when the prior value was
//     true. Task 1 verified this on application.update first, then
//     repeated the same true-then-null sequence on postgres.update
//     against a throwaway postgres record: HTTP 200, true, then null,
//     then false. This result holds on both endpoints. The brief
//     predicted a bare-boolean 400 ("schema type is bare boolean"). The
//     server instead treats a null boolean as false, the same coercion
//     domain.update's `enabled` field and compose's `createEnvFile`
//     field both show below. The shipped struct keeps
//     DetachDokployNetwork as a plain bool, not *bool - the same
//     Replicas pattern. A plain bool can never marshal a JSON null.
//     The client can never trigger the server's silent-false coercion
//     by accident. Do not change this field to *bool. A *bool can
//     marshal a JSON null. A stray nil then turns off network
//     detachment with no warning.
//
// ## serviceNetworks and icon on compose.update
//
// Both fields are new, and neither exists on compose.create - a bare
// create returns `serviceNetworks: []` and `icon: null`.
//
//	compose.update
//	  {"serviceNetworks":[{"serviceName":"web","networkIds":["NET"],
//	    "detachDokployNetwork":false}],"icon":"lucide:cloud"}
//	  -> read-back: one entry with all three keys (the server reorders
//	     them, networkIds first, but the data stays the same), and icon
//	     "lucide:cloud" stored exactly as sent.
//	compose.update {"serviceNetworks":null,"icon":null}
//	  -> read-back: serviceNetworks null (NOT []), icon null.
//
// serviceNetworks follows the same null-vs-[] split as networkIds above.
// `[]` is the fresh-create default; `null` is what an explicit clear
// produces; the two shapes are not interchangeable on read. Model
// ServiceNetworks as a pointer to a slice of a small struct (ServiceName,
// NetworkIDs, DetachDokployNetwork), with no omitempty, so a nil pointer
// clears the field to null.
//
// ## domain enabled
//
// A domain.create request naming no `enabled` key still stores `enabled:
// true`, the server's own default. Probed live against v0.30.2
// (2026-08-19). `enabled` is not part of the domain.create request shape
// the "domain.create: a fourth shape" section above already classified -
// this is a new field, not a re-check of an earlier finding.
//
//	domain.update {..., "enabled":false}            -> stores false
//	domain.update, `enabled` omitted entirely        -> silent-keep: stays
//	                                                    false (dialect B,
//	                                                    like every other
//	                                                    domain.update
//	                                                    field)
//	domain.update {..., "enabled":null}              -> HTTP 200, coerces
//	                                                    to false. Task 1
//	                                                    verified this from
//	                                                    a true-stored
//	                                                    record: true, then
//	                                                    null, then false.
//	                                                    The brief's
//	                                                    predicted 400 does
//	                                                    not happen.
//
// `enabled` shows the same null-coerces-to-false behavior as
// detachDokployNetwork and createEnvFile above. It is not a fourth
// dialect on its own. The shipped struct keeps Enabled as a plain
// bool, not *bool - the same Replicas-pattern decision as
// DetachDokployNetwork above. A plain bool can never marshal a JSON
// null. A stray nil can never silently disable a domain. Give the
// resource an Optional attribute with a Default of true, to match
// domain.create's server default.
//
// domain.toggleEnable exists and flips `enabled` in one call
// ({"domainId":"..."} only). A live check confirmed it: a domain at
// enabled:false flipped to enabled:true, and the response carried one
// extra field, requiresRedeploy. toggleEnable is REDUNDANT with
// `enabled` on domain.update. This provider deliberately does not model
// it as a client method or a resource action. Spec §3.5 asked for a
// censusExempt entry for toggleEnable, but census exemptions only cover
// endpoints the census itself walks, and the domain endpoints are not
// censused at all. This paragraph, not a censusExempt entry, is the
// correct record of the decision.
//
// ## A pattern across three fields: a null boolean coerces, it never 400s
//
// Three unrelated fields on three unrelated endpoints showed the same
// behavior, each confirmed live from a true-stored record:
// detachDokployNetwork (application.update, and separately
// postgres.update against its own throwaway record), createEnvFile
// (compose.saveEnvironment, and compose.update), and enabled
// (domain.update). None of the three rejects an explicit JSON null with
// HTTP 400. All three accept the null (HTTP 200) and silently store
// false, even when the prior stored value was true. No bare-boolean
// field probed this wave produced dialect A's "expected nonoptional,
// received undefined" 400. Treat every
// bare-boolean field this wave adds as null-coerces-to-false by default.
// Confirm the opposite live before a later task assumes a 400 exists
// anywhere on this surface.
//
// ## Wave 6b network probes (probed 2026-08-20)
//
// Task 1 probed the acceptance rig at v0.30.2, the same installer build
// wave 6a used. The probe used five scratch networks (probe-bare,
// probe-full, probe-nulls, a rejected duplicate probe-bare, and
// probe-overlay), one scratch project, and one scratch application. Every
// record was created and deleted through the API; the wave-6b task-1
// report holds the full transcripts.
//
// network.create returns the full record. network.one and network.all
// return the identical shape: networkId, name, driver, internal,
// attachable, enableIPv4, enableIPv6, mtu, ipam, createdAt,
// organizationId, serverId. All three read paths agreed on every probe in
// this wave - no create-only or read-only field turned up.
//
// v0.30.3 adds dockerId to that shape on all three read paths alike
// (probed 2026-09-01 against a fresh v0.30.3 rig). The field holds the
// Docker engine's own network id, and it reads as null on an API-created
// network before a deploy attaches it. The server uses it to detect an
// out-of-band delete or recreate of the underlying Docker network. This
// client leaves dockerId unmodeled; the JSON decoder ignores unknown
// keys. v0.30.3 also adds network.resync, a mutation with input
// {networkId}. That is an operational action, not Terraform-shaped
// state, so it stays unmodeled next to network.recreate and
// network.import.
//
// A bare create ({"name":"probe-bare"}) stores driver "bridge", internal
// false, attachable false, enableIPv4 true, enableIPv6 false, mtu null,
// and serverId null. Every one of these matches the plan's predicted
// defaults exactly - no surprises on the bool/driver group this wave.
//
// serverId is present on every read (gate A: yes). network.create,
// network.one, and network.all all return "serverId":null on a bare
// create that sends no serverId key. Task 2 keeps ServerID *string on
// both Network and CreateNetworkRequest; no censusExempt entry is needed
// for this field.
//
// mtu written as 1400 on a full create reads back as 1400 exactly, on
// both the create response and a follow-up network.one. No coercion, no
// rounding.
//
// ## ipam: an omitted key and an explicit null are not the same shape (gate D)
//
// A fully populated ipam
// ({"driver":"default","config":[{"subnet":"172.28.0.0/16",
// "gateway":"172.28.0.1","ipRange":"172.28.5.0/24"}]}) round-trips
// verbatim: same driver string, same config array, all three inner
// fields intact on both the create response and network.one. Only the
// key order changes (config before driver on read, driver before config
// on the request) - JSON object order, not a content difference. Gate D
// passes the way the plan hoped: ipam is safe to model as Optional and
// NOT Computed.
//
// The surprise is what "unset" looks like. An OMITTED ipam key on a bare
// create reads back as an EMPTY OBJECT, {} - not null, and not a
// materialized Docker default (no driver key, no config key at all
// inside it). An EXPLICIT ipam:null on create reads back as a literal
// null, the shape the plan expected. Task 1 confirmed both on separate
// creates (probe-bare omitted the key; probe-nulls sent
// {"mtu":null,"ipam":null,"serverId":null} explicitly, HTTP 200, and
// read back mtu null, ipam null, serverId null - the trio's nullable
// tolerance holds for all three, as predicted).
//
// This does not change Task 2's client: CreateNetworkRequest.IPAM carries
// no omitempty, so a nil pointer always marshals a literal JSON null, the
// probe-nulls shape, never the bare-curl probe-bare shape. The {} shape
// is only reachable by omitting the key entirely from the HTTP body,
// which this Go client never does - encoding/json has no way to omit a
// field except omitempty, and this field does not carry it. Task 3's
// flattenIPAM only needs to handle nil (-> types.ObjectNull) and a
// populated object; the {} shape never reaches it through this client.
//
// ## network.one 404 and network.remove while attached (gate B)
//
// network.one with a bogus id returns HTTP 404, body
// {"message":"Network not found","code":"NOT_FOUND","data":{"code":
// "NOT_FOUND","httpStatus":404,"path":"network.one","zodError":null}} -
// the same tRPC-OpenAPI not-found shape this client already classifies
// as ErrNotFound. Read's RemoveResource path (destination's pattern)
// applies unchanged.
//
// network.remove does NOT refuse to delete a network still referenced by
// an application's networkIds. Task 1 attached probe-full to a scratch
// application (application.update {"applicationId":"...","networkIds":
// ["<probe-full id>"]}, confirmed on the following application.one), then
// called network.remove on that same network id: HTTP 200, and the
// response body is the full deleted record, not a bare true. (This does
// not change Task 2's DeleteNetwork - it discards the response body
// regardless - but an acceptance test asserting the remove response
// should expect the record, not `true`.) The very next network.one on
// that id 404s: the network is genuinely gone. But the application record
// was never touched - a follow-up application.one still reported
// networkIds: ["<the now-deleted id>"], an orphaned reference the server
// does nothing to clean up. Task 3's resource description and Delete docs
// should say so: destroying a dokploy_network still attached to an
// application does not fail and does not detach it; the application
// keeps a dangling id in networkIds until it is next updated or
// redeployed.
//
// ## duplicate names are rejected, not accepted
//
// The plan's open question - whether the data source needs a
// never-take-[0] guard for duplicate names - assumed duplicates might be
// allowed. They are not. A second network.create with the same name as
// an existing network ("probe-bare" again) returned HTTP 400:
// {"message":"(HTTP code 409) unexpected - network with name probe-bare
// already exists ","code":"BAD_REQUEST","data":{"code":"BAD_REQUEST",
// "httpStatus":400,"path":"network.create","zodError":null}} - the
// underlying Docker 409 wrapped into a tRPC 400. Network names are unique
// server-wide, not merely within one project or environment. Task 4's
// data source can trust a name lookup to return at most one match; no
// never-take-[0] guard is needed. A name collision at resource-create
// time surfaces as a normal apply-time error from CreateNetwork.
//
// This probe ran against the host daemon only, on a single-server rig.
// Docker enforces name uniqueness per daemon, not per install: a
// multi-server install runs a separate daemon on each remote server, so
// the same name can exist on two different servers even though this
// single-daemon probe never observed a collision. The claim above ("no
// never-take-[0] guard is needed") holds only within one server; Task 4's
// data source keeps the guard anyway, and its multi-match error tells the
// caller to narrow with server_id or look the network up by id.
//
// ## overlay is accepted (gate C)
//
// {"name":"probe-overlay","driver":"overlay"} returned HTTP 200 with a
// full record: driver "overlay", the same bool/mtu/ipam defaults as a
// bridge bare-create. The rig's inner dockerd runs swarm, as predicted,
// and overlay creation needed no field beyond name and driver. Spec risk
// 6 does not fire this wave: Task 3 should add the overlay acceptance
// test, not skip it and fall back to bridge-only coverage.
//
// ## Wave 6c vault probes (probed 2026-08-22)
//
// Task 1 probed the acceptance rig at v0.30.2, the same installer build
// waves 6a and 6b used. The probe used one scratch project
// (wave6c-probe), one scratch environment, and one dev vault: OpenBao,
// run as a sibling container inside the rig's dind sandbox, joined to
// the dokploy-network overlay. Task 1 created and deleted five vault
// provider records across four provider types (hashicorp, doppler,
// infisical, scaleway). The wave-6c task-1 report holds the full
// transcripts.
//
// ## Gate B: the dev vault answers at its container name, on the first try
//
// The rig did not need the plan's fallback (--network host,
// http://127.0.0.1:8200). `docker run --network dokploy-network
// openbao/openbao:latest` joined the same overlay network Dokploy's own
// containers use. vaultProvider.testConnection reached it straight away
// at http://acc-vault:8200 - HTTP 200, body true. Task 3's StartRigVault
// helper can use this address with no extra network setup.
//
// testConnection's two failure shapes, both HTTP 400 with different
// messages:
//
//	wrong token       {"message":"HashiCorp Vault: token validation
//	                  failed (status 403)","code":"BAD_REQUEST",...}
//	unreachable url   {"message":"fetch failed","code":"BAD_REQUEST",...}
//
// Neither failure comes back as a 5xx or a timeout. Both are ordinary
// tRPC 400s with a message field verify_connection can surface directly.
// The "fetch failed" text names no host and no DNS detail - the resource
// description should say plainly that "fetch failed" usually means a bad
// URL, not a bad credential.
//
// ## Gate V: fake credentials are accepted; create never contacts the vault
//
// vaultProvider.create does not validate config against the target vault
// at all. A doppler create with serviceToken "dp.st.fake" returned HTTP
// 200 with a full record. The same held for infisical and scaleway
// creates with obviously invalid client and project ids. The server only
// calls the vault when verify_connection explicitly asks it to, through
// testConnection (gate B above). Create itself is a metadata write. This
// is the PASS branch: all six types can get full lifecycle acceptance
// coverage with fake credentials, not just stub-server unit tests.
//
// ## Gate R: config is redacted on every read, never echoed in cleartext
//
// Every secret field comes back as the literal string "********", on
// create's response, vaultProvider.one, and vaultProvider.all alike.
// hashicorp.token and doppler.serviceToken were confirmed on the
// original probe run; infisical.clientSecret and scaleway.secretKey were
// confirmed on a follow-up probe against two fresh fake records
// (probe-infisical-2, probe-scaleway-2), each checked on both its create
// response and a vaultProvider.one read-back - all four fields showed
// the identical mask, same as hashicorp and doppler. Non-secret config
// fields - mount, siteUrl, secretPath, region, apiUrl, url, projectId,
// clientId, environmentSlug - come back in cleartext. This is REDACT,
// not ECHO. Task 2's VaultProvider.Config must model only what actually
// comes back; the masked string cannot decode into anything useful.
// Task 3's Read must keep the config blocks from state rather than try
// to refresh them - the plan's gate R REDACT branch already lists the
// consequences (Sensitive attributes, no ImportStateVerify on config, a
// schema note that secret drift is undetectable).
//
// One surprise gate R does not cover: vaultProvider.create and .one both
// also return a providerType field at the TOP level of the record, one
// step above config.providerType. The two always agreed in every probe.
// Task 2's VaultProvider struct should carry ProviderType string at the
// top level too - it costs nothing and confirms the config union decoded
// to the right type.
//
// ## Read shapes: create returns the full record; one 404; one write-through proof
//
// vaultProvider.create returns the full record, not a bare true:
// vaultProviderId, name, providerType, config, assignments,
// organizationId, createdAt. .one, .all, and the bodies of .create and
// .update all agree on this field set. No create-only or read-only field
// turned up.
//
// assignments also echoes a field it was never sent: a create request
// with an entry of only {"projectId":"X"} (no environmentIds key at all)
// reads back as {"projectId":"X","environmentIds":[]}. This is a
// separate fact from gate E below (which asks whether the assignments
// ARRAY itself can be empty) - here a single ASSIGNMENT's environmentIds
// gets a server-stored empty-set default. Together the two facts make
// environment_ids safe to model as Optional+Computed with an empty-set
// Default.
//
// vaultProvider.one with a bogus id returns the ordinary shape: HTTP
// 404, {"message":"Vault provider not found","code":"NOT_FOUND",...} -
// the same tRPC-OpenAPI not-found envelope this client already
// classifies as ErrNotFound. No repeat of port.one's 400 anomaly.
//
// vaultProvider.update returns the full record too, and it genuinely
// mutates the stored secret, even though every read masks it. Task 1
// proved this rather than assumed it: it renamed a hashicorp record and
// changed its token to a value the real dev vault would reject, then
// called testConnection with only vaultProviderId (no config) - this
// reads the STORED config server-side, and it failed with the same
// "token validation failed (status 403)" gate B recorded above. A
// masked-on-read update can look like a no-op from the client's side. It
// is not one.
//
// ## Update accepts a full type swap; no RequiresReplace is needed
//
// Tested pair: hashicorp -> doppler. An update that changed a hashicorp
// record's config block outright to a doppler block - a different
// providerType, an entirely different field set - succeeded with HTTP
// 200. The read-back cleanly dropped every hashicorp-only field: no
// orphaned url, mount, or token, only the doppler fields remained. Only
// this one pair was probed; the other five type-to-type combinations
// were not tried individually, but all six share the same update
// endpoint and the same "config: any" wire shape, so there is no reason
// to expect a different type pair to behave differently. This settles
// Task 3's open question: the six config blocks can update in place.
// The blocks need no RequiresReplace plan modifier.
//
// ## Defaults: mount, siteUrl, secretPath, region, apiUrl all match the plan
//
// Task 1 probed every server-stored default gate V's PASS made
// reachable, by omitting the field on create and reading it back:
//
//	hashicorp.mount        -> "secret"
//	infisical.siteUrl      -> "https://app.infisical.com"
//	infisical.secretPath   -> "/"
//	scaleway.region        -> "fr-par"
//	scaleway.apiUrl        -> "https://api.scaleway.com"
//
// No coercion, no surprise value, no null in place of a default.
// hashicorp.namespace, the one optional field with no documented
// default, does not appear in the response at all when the request
// omits it - not null, simply absent from the JSON object. This matches
// Task 2's plan to model it as a plain string with omitempty on write,
// and to leave it unset on read when absent.
//
// ## Gate E: assignments: [] is accepted
//
// A create request with "assignments":[] returned HTTP 200 and echoed
// assignments: [] on every later read. assignments is
// Required-but-may-be-empty, not effectively min-1. Task 3's schema
// needs no length validator on it.
//
// ## Duplicate names: rejected, but through a 500 that leaks the fake secret
//
// A second create that reused the name "probe-fake" did not get the
// clean 400 wave 6b's network.create duplicate-name probe found. It
// returned HTTP 500, {"code":"INTERNAL_SERVER_ERROR",...}, with a
// message field that carries the raw failed SQL INSERT statement AND
// its bound parameters - including the request's serviceToken, in plain
// text, unmasked. The same probe was repeated on a second, unrelated
// type (hashicorp, name "probe-dup-hashicorp", fake url and token) to
// check whether the leak was a doppler-only artifact: it was not. The
// second type's failed create leaked its fake token in cleartext in the
// identical params-list shape. Observed types: doppler and hashicorp;
// the remaining four (infisical, aws, azure, scaleway) were not probed
// for this specific path, but the leak clearly comes from a
// type-agnostic layer (the SQL insert error handler, which runs after
// config validation has already succeeded for whichever type was sent)
// rather than from any per-type code, so there is no reason to expect
// the other four to behave differently. The server does reject duplicate
// names (a unique constraint on vault_provider.name), but the rejection
// path skips whatever logic redacts config on the success paths above.
//
// This matters past tidiness. Task 3's Create must AddError with the
// server's message verbatim on failure, the same pattern
// TestVaultConnection already uses. On a duplicate-name collision
// specifically, that puts the plaintext secret from the FAILED request
// straight into a Terraform diagnostic - a CI log or a terminal
// scrollback then keeps it. The provider cannot suppress this without
// breaking the general "surface the server's error text" contract every
// other endpoint relies on. This is a server-side defect, not a client
// bug to route around. Task 3's resource package doc should record it
// plainly - this paragraph is the client-layer record of it - so the
// duplicate-name path does not get treated as an ordinary validation
// error when the resource's error handling and acceptance tests get
// written.
//
// ## listSecretNames: a flat array of "path:key" strings
//
// vaultProvider.listSecretNames?vaultProviderId=&projectId= returned
// ["probe/demo:FOO"] for the one secret seeded in the dev vault (bao kv
// put -mount=secret probe/demo FOO=bar). The shape is a flat array of
// colon-joined path:key strings, not a tree and not per-path key lists.
// This confirms the plan's decision to leave the endpoint unmodeled: it
// is read-only UI surface, and one probe is enough to know its shape
// without a client method for it.
//
// ## Gate verdicts
//
// Gate V: PASS. Create accepts fake credentials for every provider type
// tried; it never contacts the real vault.
// Gate R: REDACT. Every secret field reads back masked as "********", on
// create, one, all, and update alike.
// Gate B: PASS. The sibling OpenBao container answers testConnection at
// http://acc-vault:8200 directly, with no network workaround.
// Gate E: PASS. assignments: [] is accepted on create and echoed back as
// [].
//
// # v0.30.5 census (probed 2026-09-04)
//
// The pin moved from v0.30.3 to v0.30.5 against a fresh v0.30.5 rig. The
// regenerated endpoint census differs from the v0.30.3 snapshot in four
// places, and the upstream v0.30.3...v0.30.5 router diff agrees with all
// four. None touches a request struct this client transmits.
//
//   - compose.deploy and compose.redeploy accept an optional boolean
//     freshVolumes. When true, the server runs `docker compose down
//     --volumes` before the deploy, on docker-compose stacks only. This
//     client sends composeId alone, so the server default (false) applies
//     and every deploy keeps its volumes. A destructive one-shot deploy
//     option is not Terraform-shaped state; it stays unmodeled.
//   - application.deployNginxQuickstart is new: the demo deploy behind the
//     cloud onboarding wizard. Not modeled.
//   - dnsProvider.createRecord and dnsProvider.updateRecord accept proxied,
//     and their type enum widens from A/CNAME to nine record types. The
//     dnsProvider surface stays unmodeled by decision (CHANGELOG v0.9.0).
//   - notification.createGotify, updateGotify, createNtfy, and updateNtfy
//     accept serverThreshold. No notification endpoint is modeled.
//
// Two changes do not show in the census because they live below the
// request schema.
//
// ## vaultProvider: a seventh type, phase
//
// vaultProvider.create's config is an untyped object in the OpenAPI
// document, so the census cannot see the discriminated union grow. v0.30.5
// adds providerType "phase" (Phase.dev): required token, appId, and env;
// optional path (default "/") and apiUrl (default
// "https://api.phase.dev"). Probed live: a create with fake credentials
// returned HTTP 200 and the full record; token reads back as "********"
// on the create response and on vaultProvider.one, the same REDACT shape
// as the six existing types, and the top-level providerType echoes
// "phase". testConnection against the stored fake config fails with the
// ordinary HTTP 400 {"message":"fetch failed"} shape. An unknown
// providerType is rejected with HTTP 400 ("No matching discriminator").
// This client models the six original types only. VaultProvider.Config is
// a json.RawMessage, so a phase record decodes without error, but
// dokploy_vault_provider has no phase block: its ExactlyOneOf validator
// accepts only the six existing blocks, so the resource can import a phase
// record (Read finds no populated block and logs nothing) but can never
// create or update one. Modeling phase is a wave item, not a pin bump.
//
// ## Database deploys now wait for swarm convergence
//
// deployPostgres, deployMysql, deployMariadb, deployMongo, deployRedis, and
// deployLibsql call waitForSwarmServiceConvergence after the build: the
// swarm service's tasks must reach running (45s timeout, 2s poll) before
// applicationStatus moves to done. On failure the deploy endpoint itself
// returns HTTP 500 with "Service <appName> did not converge within
// 45000ms: 0/1 tasks running (last state: ...)" and the record's
// applicationStatus reads error. Probed live: postgres.deploy with
// dockerImage alpine:3.20 (an image that exists but exits at once)
// returned the 500 after 56s and left status error; the same call with
// the default postgres:18 returned HTTP 200 after 36s, status done. Before
// v0.30.5 a database deploy reported done as soon as the swarm service
// was created or updated, whatever its tasks then did. For this provider
// the change is visible only as a better failure: the engine's Deploy call
// returns the 500 and deployAndWait surfaces it, where the same
// misconfiguration used to end in a false done.
//
// ## Other v0.30.5 changes, checked and not relevant
//
// compose.one no longer embeds git provider secrets in its nested
// github/gitlab/bitbucket/gitea relations, and github.one strips them for
// callers who are not the provider's owner or an organization owner or
// admin. This client decodes neither nested object. The compose build
// command now pins --project-directory only when the stack has mounts, and
// passes --env-file next to the compose file when createEnvFile is set;
// both are server-side build details with no API shape. schedule.update in
// cloud mode replaces the repeatable job instead of adding one; the
// self-hosted path is unchanged.
//
// # v0.30.6 census (probed 2026-09-10)
//
// The pin moved from v0.30.5 to v0.30.6 against a fresh v0.30.6 rig. The
// regenerated endpoint census is byte-identical to the v0.30.5 snapshot: no
// endpoint gained or lost a request field. The upstream v0.30.5...v0.30.6
// diff agrees. Its only router input change is a min(1) on the organization
// name, and every other change lives below the request schema.
//
// ## organization.create and organization.update reject an empty name
//
// Both procedures now validate name with min(1). Probed live: a create with
// name "" returns HTTP 400 with the zod field error "Too small: expected
// string to have >=1 characters" on name. v0.30.5 accepted it.
// dokploy_organization has no length validator, so an empty name now fails
// at apply with that message instead of at plan.
//
// ## vaultProvider: an eighth type, aws-parameter-store
//
// The discriminated union gains providerType "aws-parameter-store" (AWS
// Systems Manager Parameter Store): required region, accessKeyId, and
// secretAccessKey; optional endpoint (a URL) and parameterPath, which must
// be empty or start with "/". Probed live: a create with fake credentials
// returned HTTP 200 and the full record. secretAccessKey reads back as
// "********" on the create response and on vaultProvider.one, the same
// REDACT shape as the other types; region, accessKeyId, and parameterPath
// read back in cleartext. A parameterPath without the leading slash is an
// HTTP 400 zod error on config.parameterPath ("Parameter discovery path
// must start with /"). A create without parameterPath stores no such key.
// testConnection against the fake credentials fails with HTTP 400 "The
// security token included in the request is invalid." Like phase, the type
// stays unmodeled: VaultProvider.Config is a json.RawMessage, so an import
// decodes, and dokploy_vault_provider can neither create nor update one.
//
// ## Dockerfile builds default to the directory of the Dockerfile
//
// getDockerCommand (packages/server/src/utils/builders/docker-file.ts)
// changed its build context. v0.30.5 ran `cd <code>/<dockerContextPath or
// .>` and then `docker build -f <dockerfile> .`, so an unset
// dockerContextPath meant the repository root. v0.30.6 passes the context
// explicitly: the configured path when set, else the directory that holds
// the Dockerfile. A set path behaves as before. This is server-side build
// behavior with no API shape; the context_path description on
// dokploy_application records it.
//
// ## Other v0.30.6 changes, checked and not relevant
//
// dnsProvider gains the infomaniak and ovh types; the dnsProvider surface
// stays unmodeled by decision. The whitelabeling config replaces metaTitle
// with ogImageUrl, and ssoProvider gains domainVerified; neither surface is
// modeled. The auth layer blocks password, social, and passkey sign-in when
// enforceSSO is set; the rig bootstrap signs in with a password, and
// enforceSSO defaults to false. domain.validateDomain now also accepts the
// interface addresses of the server and IPv6 records; this client never
// calls it. server-health reads the docker default-address-pools over the
// socket instead of daemon.json. The Infisical vault client expands secret
// references and accepts a folder in a reference; both sit below the API.
//
// # project.one and project.all: isDefault on the nested environments (probed 2026-09-05)
//
// Both endpoints return each nested environment with an isDefault boolean
// next to environmentId and name. The rig (v0.30.5) returned isDefault true
// on the production environment of a fresh project. environment.update
// accepts no isDefault field (census), and the default environment refuses
// deletion, so the flag stays on one environment for the life of the
// project. dokploy_project and its data source derive
// production_environment_id from this flag, not from the name "production",
// which a user can change.
//
// ## compose.update keeps isolatedDeployment when the key is absent (probed 2026-09-05)
//
// Set both isolatedDeployment and isolatedDeploymentsVolume to true, then
// send an update with only composeId and name: compose.one read both back
// as true. Dialect B, like the rest of compose.update. v0.11.0 stopped
// sending the two fields; the server keeps whatever a v0.10.x apply stored.
//
// # API key rate limits: the default budget is 10 requests per 24 hours (probed 2026-09-05)
//
// Phase 3 probe on the rig (v0.30.5). A key minted through the tRPC
// user.createApiKey mutation with only name and metadata, the same mutation
// the Settings > API/CLI page calls, came back with rateLimitEnabled true,
// rateLimitMax 10 and rateLimitTimeWindow 86400000 (24 hours). Forty
// sequential GET /api/project.all calls with that key: the first five
// returned 200, every later call returned 401 with the body
// {"message":"Unauthorized"}, and one more call after 65 seconds still
// returned 401. Two counts per REST call fit the numbers: the plugin
// verifies the key once in the REST middleware and once in the tRPC
// context. A retry with backoff therefore cannot help: the window is a day,
// and the status does not say "rate limited". A key generated in the UI
// (Settings > Profile > API/CLI Keys > Generate New Key) with the "Enable
// Rate Limiting" switch left at its default, off, answered twelve calls in a
// row with 200: the UI sends rateLimitEnabled false, the raw mutation
// without the field gets the plugin default. acceptance/bootstrap.sh mints
// its key with rateLimitEnabled false for the same reason; the guide tells
// users to leave the switch off.
//
// # The *.deploy endpoints can run past 60 seconds (probed 2026-09-05)
//
// A dokploy_libsql create on the rig (v0.30.5) failed with "POST
// /libsql.deploy: context deadline exceeded (Client.Timeout exceeded while
// awaiting headers)" while libsql.one read the service back as running: the
// client gave up at 60 seconds, the server finished the deploy. A direct
// curl of libsql.deploy on the same record answered after 85 seconds (an
// HTTP 500, because the rig's Docker daemon could not reach ghcr.io for the
// pull at that moment; the duration is the point). The deploy endpoints are
// synchronous: pull, build, then the 45-second convergence wait of v0.30.5.
// The client therefore carries two per-attempt deadlines: 60 seconds for
// every call, 10 minutes for the eight *.deploy calls (PostDeploy). Both sit
// on the request context, so Terraform's own cancellation still applies.
//
// # libsql replica: stored, passed to the container, and ignored by sqld (probed 2026-09-05)
//
// A primary and a replica (sqldNode replica, sqldPrimaryUrl
// http://<primary appName>:5001) both deployed to done on the rig
// (v0.30.5, image ghcr.io/tursodatabase/libsql-server:v0.24.32). The
// replica's swarm service carried SQLD_NODE=replica and
// SQLD_PRIMARY_URL=<url> in its environment, and the fixed command
// "/bin/sh -c sqld --db-path iku.db --http-listen-addr 0.0.0.0:8080
// --grpc-listen-addr 0.0.0.0:5001 --admin-listen-addr 0.0.0.0:5000". That
// command bypasses the image's docker-wrapper.sh, the only place that turns
// SQLD_NODE and SQLD_PRIMARY_URL into --primary-grpc-url, and sqld itself
// reads SQLD_PRIMARY_GRPC_URL, not SQLD_PRIMARY_URL. So the replica ran as
// a second primary: a row inserted through the primary's HTTP API was "no
// such table" on the replica.
//
// Two workarounds probed. SQLD_PRIMARY_GRPC_URL in env alone fails: sqld
// rejects --grpc-listen-addr next to --primary-grpc-url, the container
// exits, and the deploy reports "did not converge". A command override
// works: "sqld --db-path iku.db --http-listen-addr 0.0.0.0:8080
// --admin-listen-addr 0.0.0.0:5000 --primary-grpc-url http://<primary
// appName>:5001" (no --grpc-listen-addr). With it the replica answered
// count(*) = 1 for the primary's row at replication_index 2. libsql.deploy
// applies a changed command on redeploy; when the new container fails,
// swarm rolls the service back to the previous spec and the deploy still
// reports done, which looks like "the redeploy ignored the change".
//
// # Write-only secrets: an absent databasePassword keeps the stored value (probed 2026-09-05)
//
// postgres.update, mysql.update and libsql.update without a databasePassword
// key keep the stored password: postgres.one, mysql.one and libsql.one still
// report it afterwards. An explicit "" stores "" on postgres and libsql. The
// provider therefore never puts "" on the wire for this field: every
// Update*Request carries databasePassword with omitempty, and a resource
// hands it "" when it has nothing to send (tfutil.SecretToUpdate, the
// write-only companion with an unchanged version). mysql.update and
// mariadb.update keep their databaseRootPassword exception (an explicit ""
// clears, an absent key keeps, a null 400s; see UpdateMysqlRequest): the
// generic engine resends the server's value for it when the write-only
// version did not change (resolveCredentials in internal/resources/database).
//
// # Database passwords: .update changes the record only (probed v0.32.1, 2026-12-31)
//
// The postgres, mysql, mariadb and mongo images read the password only when
// they start with an empty data directory. An .update with a new password
// plus a .deploy therefore leaves the old password in use, while .one reports
// the new one. <engine>.changePassword {<engine>Id, password} runs the change
// inside the running container and then stores it; mysql and mariadb also
// take type "root". It exists since v0.29.13 or earlier. Its answers:
//
//   - true: the new password works at once, the old one does not, and a
//     later .deploy keeps it that way.
//   - 400 "No running container found for <appName>": the service never
//     deployed, or it is stopped. Nothing changes.
//   - 500 "Command execution failed: ...": the database still starts, or the
//     stored password (mongo) or root password (mysql, mariadb) is not the
//     real one. Nothing changes. Before v0.31.0 the text can hold the command
//     line, and with it the passwords.
//
// A .deploy can be "done" before Swarm replaces the container. Probed on
// v0.32.3 (2027-01-02): about 5 seconds after the .deploy call, all four
// engines gave the 400 or the 500 above for 1 to 2 seconds. The first start of
// mariadb took 15 seconds. During a first start, mysql and mariadb also
// answer "Access denied" for about one second, from their temporary server.
//
// redis reads its password from the service spec at each start, so a .deploy
// is enough, and its changePassword (CONFIG SET) does not survive a restart.
//
// # Phase 2 records: sshKey, server, certificates, ai, registry (probed 2026-09-05)
//
// Every finding below comes from the acceptance rig on Dokploy v0.30.5.
//
// ## Create bodies that carry nothing
//
// sshKey.create, every notification.create<Type>, gitlab.create and
// bitbucket.create answer HTTP 200 with an EMPTY body. ai.create answers
// with a literal []. None of these records has a unique name, so the client
// recovers each new id with createAndLocate over the type's list endpoint,
// the helper that backup.create needed first. gitea.create returns a partial
// record ({giteaId, clientId, giteaUrl}). server.create, certificates.create,
// registry.create and organization.create return the full record.
//
// ## Dialects
//
//	sshKey.update        dialect B: absent keeps; null clears description
//	server.update        dialect A: every field required; command must be a
//	                     string; sshKeyId null clears the key
//	certificates.update  dialect B: {certificateId, name} keeps the PEM fields
//	registry.update      dialect B: {registryId, registryName} keeps the rest;
//	                     imagePrefix null stores null, "" stores ""
//	ai.update            an upsert: a partial body is an HTTP 500 "Failed
//	                     query: insert into ai ... default"; send every field
//	notification.update* partial keeps; a null string is a 400; "" stores "";
//	                     a body with only name is a 500 "No values to set"
//	gitlab.update        partial keeps; null strings are a 400
//
// ## Secrets on the read path
//
// sshKey.one returns privateKey, certificates.one returns privateKey, ai.one
// returns apiKey, gitlab.one returns secret, bitbucket.one returns
// appPassword and apiToken, gitea.one returns clientSecret, and
// notification.one returns every channel secret, all in cleartext.
// registry.one is the exception: it omits password, while registry.create
// and registry.all include it. A resource whose read path lacks the secret
// keeps the configured value in the state (the vault provider pattern).
//
// ## Enums and required fields recovered from zod errors
//
//   - server.serverType: "deploy" | "build".
//   - registry.registryType: "cloud" only; imagePrefix is required at
//     create, and "" is accepted.
//   - registry.registryUrl: a hostname or hostname:port, no scheme.
//     registry.create runs `docker login` on the server before it stores
//     the record: a registry that the Dokploy daemon cannot reach fails with
//     an HTTP 400 "Command execution failed". The daemon performs the login,
//     so the acceptance suite publishes a registry:2 container on the
//     daemon's loopback and uses localhost:<port>, which the daemon treats
//     as an insecure (plain HTTP) registry by default.
//   - sshKey.create validates the private key format ("Invalid private key
//     format"); sshKey.generate {type: rsa|ed25519} returns a valid pair.
//   - sshKey.create and certificates.create require organizationId; the
//     resources take it from organization.active.
//
// ## Not-found statuses
//
// sshKey.one, server.one, certificates.one, ai.one, registry.one,
// notification.one, gitlab.one, bitbucket.one, gitea.one and user.one answer
// 404 for an unknown id. organization.one answers 403 "You are not a member
// of this organization" for an unknown id; it has no 404.
package client

// # v1.3.0 records (probed 2026-09-16 on a fresh v0.30.6 rig)
//
// ## The operational settings on the five engine .update endpoints (#51)
//
// postgres.update stands in for mysql, mariadb, mongo and redis: the census
// shows the same seven columns on every one of them. A fresh record reads
// command, args, cpuLimit, cpuReservation, memoryLimit and memoryReservation
// as null and replicas as 1. An update that sets all seven reads them back
// verbatim (args as a JSON array). An update that carries only the id and
// name keeps every one of them: dialect B, as expected. An update with an
// explicit null on the six nullable columns clears each to null. Two edge
// shapes decide the resource side:
//
//   - args: [] is stored and read back as [] (not null). The resource
//     collapses [] and null to a null list (tfutil.StringListOrNull) and a
//     SizeAtLeast(1) validator keeps config from expressing [].
//   - cpuLimit: "" is stored and read back as "". tfutil.StringOrNull
//     collapses it, and a LengthAtLeast(1) validator rejects it in config.
//   - the four limits: Dokploy's calculateResources (packages/server/src/
//     utils/docker/utils.ts) reads each with Number.parseInt and passes the
//     result to swarm as MemoryBytes or NanoCPUs. A deploy with memoryLimit
//     "512m" failed on the rig with "invalid memory value 512: Must be at
//     least 4MiB"; "0.5" for a CPU parses as 0, which swarm reads as no
//     limit. The values are whole numbers of bytes and nano-CPUs. The
//     application and libsql descriptions said "Docker notation" until
//     v1.3.0; the five engines validate the shape at plan time.
//   - replicas: null is ACCEPTED (HTTP 200) and stored as 0. The zod schema
//     is nullable here, unlike application.update. A 0 would scale the
//     service to zero tasks on the next deploy, so every engine's update
//     request carries a bare int64 and the resource always supplies its
//     Optional+Computed value (default 1).
//
// ## mongo replicaSets (#51)
//
// mongo.create with replicaSets true stores true; mongo.update with false
// stores false; an update with null stores false. A deploy converges with
// the switch in both directions on a running instance (mongo:7: true ->
// done in 94s including the image pull, false -> done in 16s, true again ->
// done), so replica_sets is an in-place update plus redeploy, never a
// replace.
//
// ## vaultProvider phase and aws-parameter-store, re-probed (#50)
//
// The zod field lists match the v0.30.5 and v0.30.6 records above. A phase
// config without token, appId and env is an HTTP 400 naming those three; a
// create with them stores path "/" and apiUrl "https://api.phase.dev" when
// both are omitted. An aws-parameter-store config without region,
// accessKeyId and secretAccessKey is an HTTP 400 naming those three, and a
// parameterPath of "nope" is an HTTP 400 "Parameter discovery path must
// start with /" on config.parameterPath.
//
// # v1.4.0 records (probed 2026-09-16 on the same v0.30.6 rig)
//
// ## application.update: preview deployments, rollback, build settings (#52)
//
// application.one returns every column of the three groups. A fresh record
// reads title null, subtitle null, isPreviewDeploymentsActive false,
// previewEnv/previewBuildArgs/previewBuildSecrets null, previewCertificateType
// "none", previewCustomCertResolver null, previewHttps false, previewLabels
// null, previewLimit 3, previewPath "/", previewPort 3000,
// previewRequireCollaboratorPermissions true, previewWildcard null,
// rollbackActive false, rollbackRegistryId null, buildServerId null,
// buildRegistryId null, cleanCache false, dropBuildPath null.
//
// application.update is dialect B for all of them: an update that carries
// only applicationId and name keeps previewLimit 7 and title "T2". An
// explicit null is accepted on every column except previewCertificateType
// ("Invalid option: expected one of letsencrypt|none|custom") and stores
// null, including on the bool and number columns (isPreviewDeploymentsActive,
// previewLimit, previewPort, previewRequireCollaboratorPermissions,
// rollbackActive, cleanCache all read back null); previewHttps null reads
// back false. An empty string is stored as "" on every text column, and
// previewLabels [] is stored as []. previewLimit "x" is a 400 "expected
// number, received NaN".
//
// The three id columns are checked: rollbackRegistryId and buildRegistryId
// with an unknown id fail with an HTTP 500 "Failed query" (a foreign key),
// and buildServerId with an unknown id is an HTTP 401 "You are not
// authorized to access this build server". Each accepts null.
//
// ## domain.byComposeId and the domain walk (#53)
//
// domain.byComposeId exists and mirrors domain.byApplicationId: each row
// embeds the parent record (compose or application) and a
// previewDeploymentId. domain.all is a 404. project.all embeds, per
// environment, the applications and compose lists with their ids, and
// environment.one embeds a compose list next to the applications list.
//
// # v1.5.0 records (probed 2026-09-17 on the same v0.30.6 rig)
//
// ## project env (#54)
//
// project.one returns env ("" on a fresh project) and project.all carries
// it too. project.create accepts env AND stores it, unlike
// environment.create. project.update is dialect C for env: an absent key
// keeps the stored value, an explicit null is an HTTP 400 "expected string,
// received null", and "" clears it. environment.one on an environment of
// the project reports its own env ("") while the project envelope inside it
// shows the project value: the environment does not inherit it.
//
// ## server.updateBuildsConcurrency (#54)
//
// A fresh server reads buildsConcurrency 1. The endpoint requires both
// serverId and buildsConcurrency: an absent or string value is an HTTP 400
// "expected number, received NaN", and 0 or null is "Too small: expected
// number to be >=1". A value of 100 is accepted. A full-body server.update
// keeps the stored value.
//
// ## compose.deploy freshVolumes (#54)
//
// compose.deploy and compose.redeploy accept freshVolumes and answer
// {"success": true, "message": "Deployment queued"}; the server stores
// nothing for it, so the resource models it as a provider-only attribute.
//
// ## github githubUrl (#54)
//
// Not probed: the rig has no GitHub App (a browser-bound install). The
// field name comes from the Dokploy schema; the data source reads it as a
// nullable string.
//
// # v1.6.0 records (probed 2026-09-17 on the same v0.30.6 rig)
//
// ## The tag router (#63)
//
// tag.all, tag.one and tag.create return {tagId, name, color, createdAt,
// organizationId}. tag.create needs name; color is optional, nullable, and
// stored without validation ("red" round-trips). A duplicate name in the
// organization is an HTTP 400 that quotes the failed insert. tag.update is
// dialect B: an absent key keeps the stored value, null clears color, and
// name rejects null ("expected string, received null") and "" ("Too small:
// expected string to have >=1 characters"); a body with only tagId is an
// HTTP 400 "No values to set". tag.remove cascades to the project
// assignments and answers 404 on a second call. tag.byProjectId does not
// exist (404 "Not found").
//
// project.one and project.all embed projectTags: [{id, projectId, tagId,
// tag: {...}}]. project.create ignores a tagIds key. tag.assignToProject is
// one insert and fails with HTTP 400 on a duplicate pair;
// tag.removeFromProject answers {"success": true} whether or not the pair
// existed. tag.bulkAssign deletes every assignment of the project and
// inserts the list: [] clears, a duplicate id in the list fails the insert
// after the delete (the project ends with no tags), an unknown id is an
// HTTP 404 "One or more tags not found in your organization", and null is
// an HTTP 400 "expected array, received null". application.one has no
// tags: the router is project-level only.
//
// # v0.30.7 census (probed 2026-09-19)
//
// The pin moved from v0.30.6 to v0.30.7 against a fresh v0.30.7 rig. The
// endpoint census gained one entry, stripe.startFreeTrial (Dokploy Cloud
// billing); no endpoint this client sends to gained or lost a request field.
// The upstream v0.30.6...v0.30.7 compare agrees: three commits, all in the
// billing, trial and onboarding UI, the Stripe webhook and router, and a
// trial email. Nothing below the request schema changed for a self-hosted
// server.
//
// # v0.32.3 census (probed 2027-01-02)
//
// The pin moved from v0.32.1 to v0.32.3 against a fresh v0.32.3 rig. The
// census agrees with the upstream v0.32.1...v0.32.3 compare of the db schema
// and the routers.
//
// Changes, checked:
//
//   - project.create and project.update take icon (v0.32.2, migration 0229),
//     an https:// link of up to 2048 characters. On update an absent key
//     keeps the value, and null and "" clear it. project.one and project.all
//     return it. Any other value is an HTTP 400 "Use a link that starts with
//     https://".
//   - application.update and compose.update apply the same check to icon,
//     and also accept a data:image/ URI. An icon name such as
//     "lucide:rocket", which v0.32.1 stored, is an HTTP 400. "" reads back
//     as null.
//   - healthCheckSwarm takes StartInterval (v0.32.3), on all seven service
//     types. An older server rejects the key.
//   - updateConfigSwarm and rollbackConfigSwarm: an absent Parallelism is
//     stored as 1. Order stays required. The provider keeps parallelism
//     required, because a default would read back as a drift.
//   - project.remove with a service in the project is an HTTP 400 "Cannot
//     delete project: it has active services". v0.32.1 deleted the records
//     of the services with the project.
//   - application.one, compose.one, and server.one no longer return
//     deployments, and application.one no longer returns previewDeployments.
//     The client reads deployment.allByType and previewDeployment.all.
//   - compose.delete with deleteVolumes false keeps the files directory of
//     the service, and deletes only the code directory.
//
// Not modeled: environment.connections, environment.usage, and
// environment.volumeSizes, reads for the dashboard.
//
// # v0.32.1 census (probed 2026-12-30)
//
// The pin moved from v0.32.0 to v0.32.1 against a fresh v0.32.1 rig. The
// census agrees with the upstream v0.32.0...v0.32.1 compare of the db schema
// and the routers.
//
// Changes, checked:
//
//   - application.saveGithubProvider and compose.update take triggerTags,
//     glob patterns (micromatch) for the tag names that start a deploy. null
//     clears, an absent key keeps the stored list, and [] is stored as []:
//     both an empty and a null list match every tag. The server trims each
//     pattern and rejects "" (HTTP 400). A change of the source or of
//     triggerType keeps the list.
//   - scheduleType gains postgres, mysql, mariadb, mongo, redis, and libsql,
//     each with its own id column. A type without its id, or with another
//     id, is an HTTP 400 "This redis schedule must target exactly one
//     redis". An absent shellType is "sh" for a database and "bash" for each
//     other type. The delete of a database deletes its schedules.
//   - The vault config union gains providerType "onepassword":
//     serviceAccountToken (masked on read) and environmentId, both required
//     and not empty. create stores fake credentials without a check;
//     testConnection answers HTTP 400 "1Password: authentication failed".
//
// Not modeled: deployment.lastByEnvironment, a read for the dashboard.
//
// # v0.32.0 census (probed 2026-12-24)
//
// The pin moved from v0.31.13 to v0.32.0 against a fresh v0.32.0 rig. The
// census agrees with the upstream v0.31.13...v0.32.0 compare of the db
// schema and the routers.
//
// Migration 0222 dropped columns. The server strips the key from a request
// (HTTP 200) and leaves it out of each read:
//
//   - certificates autoRenew; server and schedule description; application
//     title, subtitle, and enabled; gitea lastAuthenticatedAt; user
//     isRegistered. The client still sends the first group, because an older
//     server.update requires description. The resources keep the configured
//     value in the state (tfutil.StringOrKept).
//
// Changes, checked:
//
//   - The 24 notification create and update endpoints take projectIds. null
//     selects every project and clears a stored list; an absent key on an
//     update keeps the list. [] is an HTTP 400. Unknown ids alone are an
//     HTTP 400 "None of the selected projects exist in this organization",
//     but next to a known id the server drops them without an error. A
//     deleted project stays in the list, so that a channel never widens to
//     every project. Only appDeploy, appBuildError, databaseBackup, and
//     volumeBackup read the list.
//   - user.createApiKey takes access, a union on type: readOnly {resources},
//     custom {capabilities, resources}, and role (enterprise license, HTTP
//     403 without it). An explicit null is an HTTP 400. resources null
//     selects everything that the owner reaches; an id out of reach is an
//     HTTP 403. The server adds each id that the key creates to a stored
//     resources list. No endpoint updates access.
//   - An API key with access gets HTTP 403 from user.get, and 401 from the
//     lists of server, destination, registry, sshKey, and notification.
//     user.session, organization.active, and project.all work. A readOnly
//     key reads an env column as "[redacted]". CurrentUserID thus reads
//     user.session, and ListAPIKeys needs a key without access.
//   - application.update takes previewIsolatedVolumes. The migration stored
//     false on each existing application; a new one reads true.
//   - mcp.updateSettings {enabled} (instance owner only) sets
//     webServerSettings.mcpEnabled. true without an HTTPS domain is an HTTP
//     400. The value stays when the domain goes away.
//   - server.checkConnection (GET, serverId) runs `echo ok` over SSH. A
//     server without a key is an HTTP 500 "No SSH key available for this
//     server".
//   - previewDeployment.create {applicationId, branch | tag} stores a preview
//     and queues its deploy. An application with a git source takes a branch,
//     and one with a Docker image takes a tag; any other set is an HTTP 400.
//     A second call for the same branch or tag returns the first id and
//     deploys again. More previews than previewLimit is an HTTP 412. The
//     endpoint ignores isPreviewDeploymentsActive. previewStatus is "idle" in
//     the queue, then "running", then "done" or "error". A missing id is an
//     HTTP 404 on one and delete.
//   - schedule, backup, volumeBackups, and settings.updateLogCleanup reject
//     an invalid cron expression (HTTP 400). 5 fields, 6 fields, and an alias
//     such as "@daily" pass.
//
// Not modeled:
//
//   - resourceLimitProfile.*, custom roles, and the audit log: they need an
//     enterprise license.
//   - mcp.revokeConnection: the connections belong to a user who signs in
//     from an AI client.
//
// # v0.31.13 census (probed 2026-12-21)
//
// The pin moved from v0.31.12 to v0.31.13 against a fresh v0.31.13 rig. The
// census agrees with the upstream v0.31.12...v0.31.13 compare of the db
// schema and the routers.
//
// Changes, checked:
//
//   - The azureDevops router (Git > Azure DevOps) authenticates with a
//     personal access token. azureDevops.create returns no body, so
//     CreateAzureDevops finds the new id in azureDevops.azureDevopsProviders.
//     azureDevops.one strips personalAccessToken. azureDevops.update keeps
//     the stored token when personalAccessToken is "" or absent, and it
//     ignores sharedWithOrganization (gitProvider.toggleShare sets it). The
//     server removes a trailing slash from organizationUrl.
//     gitProvider.getAll gains an azureDevops summary {azureDevopsId,
//     organizationUrl}.
//   - application.saveAzureDevopsProvider is dialect A like the other saves:
//     every key except enableSubmodules is required. It takes no
//     watchPaths. application.update and compose.update gain the
//     azureDevops columns; compose.update is dialect B, so the compose
//     request sends them as null to clear them. sourceType gains
//     "azure-devops" on both.
//   - destination.create, update, and testConnection no longer require
//     accessKey and secretAccessKey. Both or neither must be set. A
//     destination without keys stores "" for both and uses the IAM role or
//     the environment credentials (rclone --s3-env-auth). Only an
//     organization owner can create one, and only on a self-hosted server.
//     destination.update with "" clears the stored keys.
//   - settings.updateS3EnvAuth {enabled} (instance owner only) sets
//     webServerSettings.s3EnvAuthOrganizationId to the active organization
//     of the API key, or to null. A keyless destination backs up from the
//     Dokploy host only for that organization.
//
// Not modeled:
//
//   - gitProvider.updateRepositoryExclusions and repositoryExclusions: they
//     need an enterprise license.
//   - admin.setupMonitoring and server.setupMonitoring now take agentConfig
//     (the monitoring agent) instead of metricsConfig. The provider never
//     modeled metricsConfig, and it does not model the agent either.
//   - notification.receiveNotification is gone. The client never called it.
//
// # v0.31.12 census (probed 2026-12-15)
//
// The pin moved from v0.31.11 to v0.31.12 against a fresh v0.31.12 rig. The
// endpoint census is byte-identical to the v0.31.11 snapshot. The upstream
// v0.31.11...v0.31.12 compare agrees: it updates dependencies, changes the
// Stripe billing router (Dokploy Cloud only), and removes the legacy Next.js
// UI. Nothing below the request schema changed for a self-hosted server.
//
// # v0.31.11 census (probed 2026-12-11)
//
// The pin moved from v0.31.9 to v0.31.11 against a fresh v0.31.11 rig.
// v0.31.10 has no change of its own. The census agrees with the upstream
// v0.31.9...v0.31.11 compare of the db schema and the routers: it adds
// organization.updateSignInRequirement.
//
// Changes, checked:
//
//   - The organization table gains signInRequirement (none, two_factor, or
//     passkey; default none). organization.one, .all, and .active return
//     it. organization.update strips it.
//   - organization.updateSignInRequirement {requirement} has no
//     organization id: it changes the active organization of the API key.
//     The caller must be the owner and must meet the requirement, or the
//     answer is HTTP 400: "Enable two-factor authentication on your account
//     first." for two_factor without TOTP, and "Sign in with a passkey or
//     with this organization's SSO first." for passkey from an API key. The
//     check reads user.two_factor_enabled, so the acceptance test sets that
//     column in the rig database. A blocked member keeps API key access.
//   - sshKey.create and backup.create return the created row instead of
//     true. The client ignores both responses and finds the record through
//     the list endpoints, so nothing changes.
//   - sshKey.generate works again. The acceptance tests still make their
//     key pairs in Go.
//
// Not modeled:
//
//   - organization.signInCompliance, user.signInRequirementStatus, and
//     user.signInRequirementOrgs: reports for the Dokploy UI.
//   - The session columns authMethod and authProviderId: session state.
//
// # v0.31.9 census (probed 2026-12-09)
//
// The pin moved from v0.31.8 to v0.31.9 against a fresh v0.31.9 rig. The
// census agrees with the upstream v0.31.8...v0.31.9 compare of the db schema
// and the routers: it adds project.reassign and
// settings.fixCertificateConflicts. The UI moved to TanStack Start; the API
// paths stay the same.
//
// Changes, checked:
//
//   - project, environment, and the eight service tables gain assignedTo
//     (the user id, nullable). project.create, environment.create, and each
//     service create set the user of the API key; a service from before
//     v0.31.9 reads null. No create or update endpoint accepts the field.
//     project.one returns it for the project and for each of its
//     environments. environment.one and environment.byProjectId do not
//     return it, so GetEnvironmentWithAssignee reads project.one. Each
//     service .one returns it, but the response of a service create has
//     null: the endpoint sets the value after the insert.
//   - project.reassign {userId, projectIds, environmentIds, services:
//     [{id, type}]} (admin only) requires all four keys; an absent list is
//     HTTP 400. A user who is not a member is HTTP 404. A selected project
//     also moves each environment and service in it with the same assignee
//     as the project; a selected environment or service moves alone. A
//     target with the member role also gets the items in its accessed
//     lists. No call clears an assignment.
//   - compose serviceNetworks entries gain attachDokployNetwork (optional
//     boolean). The update rejects it together with detachDokployNetwork
//     (HTTP 400). The deploy adds dokploy-network to the service only when
//     isolated deployment is off; a service with a domain is on that
//     network already. An entry with networkIds [] is valid, but
//     networkIds stays required: a null is HTTP 400.
//   - sshKey.generate answers HTTP 500 ("Cannot read properties of
//     undefined (reading 'generateKeyPairSync')"). The provider does not
//     call it; the acceptance tests make their key pairs in Go.
//   - user.remove gives the git providers of the user to the owner of the
//     organization; before, they cascaded away with the user.
//
// Not modeled:
//
//   - settings.certificateConflicts and settings.fixCertificateConflicts:
//     a check and an imperative repair of Let's Encrypt certificates that
//     shadow an uploaded certificate in the Traefik files of a host. The
//     responses of certificate.create, certificate.update, domain.create,
//     domain.update, and settings.assignDomainServer gain a
//     certificateConflicts list, which the read structs ignore.
//
// # v0.31.8 census (probed 2026-12-04)
//
// The pin moved from v0.31.7 to v0.31.8 against a fresh v0.31.8 rig. The
// census agrees with the upstream v0.31.7...v0.31.8 compare of the db schema
// and the routers.
//
// Changes, checked:
//
//   - destination gains encryptionEnabled (boolean, default false) and
//     encryptionKey (encrypted at rest, at least 16 characters). create
//     answers HTTP 400 "An encryption key is required to encrypt backups"
//     when encryptionEnabled is true and no key is set. update answers HTTP
//     400 "The encryption key cannot be changed" when a stored key exists
//     and the request carries a different one; an absent key keeps it.
//     An update without the key keeps the stored one, also when it sets
//     encryptionEnabled back to true. destination.one and destination.all
//     return "" for a key that is encrypted at rest, and the cleartext key
//     otherwise (the rig, probed 2026-12-04). So the update never sends the
//     key, a key change replaces the destination, and Read keeps the key
//     from the state.
//   - New backup files start with the appName of their backup, and the
//     retention applies to the files of each backup only. The provider does
//     not read backup files.
//
// Not modeled:
//
//   - application.setHighAvailability: a UI shortcut. It writes replicas,
//     placementSwarm (a node.id spread preference, and node.role==worker for
//     workersOnly), updateConfigSwarm and rollbackConfigSwarm. Those columns
//     belong to the replicas and swarm attributes, so a separate attribute
//     would fight them. The usage guide shows the same settings in HCL.
//   - application.rebalanceHighAvailability: an imperative force update.
//
// # v0.31.7 census (probed 2026-12-02)
//
// The pin moved from v0.31.6 to v0.31.7 against a fresh v0.31.7 rig. The
// census agrees with the upstream v0.31.6...v0.31.7 compare of the db schema
// and the routers. No change broke the v1.12.1 provider.
//
// Changes, checked:
//
//   - application.update and the six engine .update endpoints accept a new
//     logDriverSwarm column, {Name?, Options?: map of strings}, zod strict.
//     Dokploy sets the LogDriver of the swarm service only when Name is set,
//     so swarm.log_driver requires name. The column is the twelfth swarm
//     column, with the same dialect B rules as the other eleven.
//   - server.one and server.all return a new isCloudServer flag. The client
//     ignores it.
//
// Not modeled:
//
//   - cloudServer.*, and the cloud server checks on server.remove,
//     server.update, sshKey.remove and organization.delete: Dokploy Cloud
//     billing. A self-hosted server has no cloud servers.
//
// # v0.31.6 census (probed 2026-12-01)
//
// The pin moved from v0.31.4 to v0.31.6 against a fresh v0.31.6 rig. The
// census agrees with the upstream v0.31.4...v0.31.6 compare of the db schema
// and the routers. v0.31.6 is a fix release on top of v0.31.5.
//
// Changes that broke the v1.12.0 acceptance suite, fixed in this release:
//
//   - Since v0.31.5, user.createUserWithCredentials and the better-auth
//     password endpoints reject a password without an uppercase letter, a
//     lowercase letter, a digit, and a special character (HTTP 400, "Input
//     validation failed"). The provider passes the password through; only
//     the test passwords and the dokploy_user description change.
//   - Since v0.31.6, registry.all no longer returns the password, so no read
//     path does. dokploy_registry with password_wo resent the password that
//     registry.all returned when the version did not change, and so stored
//     "". The update now leaves the password key out, and registry.update
//     (a partial update) keeps the stored one.
//
// Other changes, checked:
//
//   - application.update and the five engine .update endpoints accept a new
//     shmSize column (the size of /dev/shm). They are dialect B, so the
//     provider keeps the stored value. It is in censusExempt, not modeled.
//   - sshKey privateKey is encrypted at rest. The API reads and writes the
//     plain key, so the dokploy_ssh_key round trip does not change.
//
// Not modeled:
//
//   - forwardAuth.setAllowlist and the ssoAllowed* application columns: an
//     enterprise (proprietary) SSO feature.
//   - allowedDomains and requireHttps on the custom role endpoints, which
//     the provider does not manage.
//   - ownershipTransfer.*, organization.updateSensitiveActionVerification and
//     sensitiveAction.verifyPassword: account and session security, not
//     stored service configuration.
//
// # v0.31.4 census (probed 2026-11-17)
//
// The pin moved from v0.31.2 to v0.31.4 against a fresh v0.31.4 rig. The
// census agrees with the upstream v0.31.2...v0.31.4 compare of the db schema
// and the routers.
//
// Changes that broke the v1.11.3 provider, fixed in this release:
//
//   - Since v0.31.3, ai.update answers HTTP 400 "Changing the API URL
//     requires entering the API key again" when apiUrl changes and apiKey is
//     the mask. The api_key_wo path sent the mask when the version did not
//     change; it now sends the write-only key when api_url changes. An
//     absent apiKey now keeps the stored key, but the client always sends it.
//
// Other changes, checked:
//
//   - registry.update no longer accepts organizationId and createdAt (zod
//     strips them). The client sent neither; only censusExempt entries go.
//   - application.update does not accept the new previewForwardAuthEnabled
//     column. forwardAuth.setPreviewEnabled sets it, and it is an
//     enterprise (proprietary) feature.
//   - domain.generateDomain and canGenerateTraefikMeDomains check that the
//     server belongs to the caller's organization.
//   - schedule.list asks for an owner or admin role for every schedule type.
//
// Not modeled:
//
//   - sandbox.* (create, exec, kill, remove, setTimeout, writeFile): short
//     lived containers with a timeout. They are runtime objects, not stored
//     configuration.
//   - project.saveOnboardingStep, server.connectFailure, server.setupLog,
//     the onboarding field of server.generateConnectCommand, and
//     fromOnboarding on stripe.createCheckoutSession: Dokploy Cloud
//     onboarding.
//
// # v0.31.2 census (probed 2026-11-15)
//
// The pin moved from v0.31.0 to v0.31.2 against a fresh v0.31.2 rig. v0.31.1
// is a security release, and v0.31.2 adds two features. The census agrees
// with the upstream v0.31.0...v0.31.2 compare of the db schema and the
// routers.
//
// Request fields that the server no longer accepts (zod strips them, so a
// body with them still gets an HTTP 200). This client sent none of them;
// only censusExempt entries go:
//
//   - environmentId on every service update (application, compose, libsql,
//     and the five database engines). The move endpoints stay.
//   - projectId on environment.update, and every field except name,
//     description and env on project.update.
//   - every parent column and serviceType on mounts.update.
//   - appName and organizationId on schedule.create and schedule.update, and
//     appName on volumeBackups.create and volumeBackups.update.
//   - every server-managed column on user.update. allowImpersonation is new
//     there; user.update writes the caller's own profile, which this
//     provider does not model.
//
// Changes that broke the v1.11.2 provider, fixed in this release:
//
//   - volumeBackups.create answers HTTP 401 "This volume does not belong to
//     the service." unless the service has a mount of type volume with that
//     volumeName, or (compose only) the name starts with "<appName>_" or the
//     container named by serviceName mounts it. A database gets the mount
//     "<appName>-data" at create. volumeBackups.update checks the same rule
//     when the volume name or the service name changes, and refuses a
//     parent change ("cannot be moved to another service").
//
// Other changes, checked:
//
//   - application build fields (dockerfile, the build paths,
//     dockerContextPath, publishDirectory) must match
//     ^([a-zA-Z0-9._@+/][a-zA-Z0-9._@+/-]*)?$ with no ".." segment;
//     dockerBuildStage, railpackVersion and herokuVersion must match
//     ^([a-zA-Z0-9][a-zA-Z0-9._-]*)?$. compose.create checks composePath the
//     same way. A bad value is an HTTP 400 at apply.
//   - getWebServerSettings no longer returns sshPrivateKey, and masks the
//     metrics token for a role below admin. sshKey.one, registry.one and
//     the deploy webhook token are masked for read-only roles only. The
//     provider needs an owner or admin key, so its reads are unchanged.
//   - The update<Type> notification endpoints compare the type id of the
//     body with the stored one. The client sends the stored id.
//
// Not modeled:
//
//   - projectExportImport.export, importPreview and import move a project
//     between servers as an encrypted bundle. These are one-shot
//     operations, not stored configuration.
//   - server.generateConnectCommand and server.connectStatus make a one-time
//     token and an SSH key; the remote server then registers itself. The
//     token expires, so the result cannot stay in a state.
//
// # v0.31.0 census (probed 2026-11-05)
//
// The pin moved from v0.30.10 to v0.31.0 against a fresh v0.31.0 rig. The
// census agrees with the upstream v0.30.10...v0.31.0 compare of the db
// schema and the routers.
//
// Modeled in this release:
//
//   - compose.update gains pullImages, a NOT NULL boolean with a false
//     default: each deploy runs `docker compose up` with `--pull always`,
//     on docker-compose stacks only (utils/builders/compose.ts). It is
//     pull_images on dokploy_compose, Optional+Computed with a false default
//     like enable_submodules.
//   - backup.create and backup.update gain customName, the middle part of
//     each file name (utils/backups/utils.ts getBackupFileName). The zod
//     schema is trimmed, at most 100 characters, optional and not nullable,
//     so the client sends "" for no custom name. It is custom_name on
//     dokploy_backup and dokploy_web_server_backup.
//   - telemetryProvider is a new router: a log and metric destination that
//     a Vector agent (timberio/vector) ships to. Probed live: create returns
//     the record; one, all, create and update never return endpoint, apiKey
//     or apiSecret. update is dialect B, and extraConfig MERGES into the
//     stored object: a key set to null stays as a null value, a null
//     extraConfig clears the object. A type change nulls the three
//     credential columns and extraConfig unless the body sets them. The
//     server rejects a signal that the type cannot send ("Grafana Loki cannot
//     send metrics") and a missing required field of the type.
//   - telemetryProvider.deployOnServer without serverId stores the selection
//     in webServerSettings.telemetryProviderIds and starts the
//     dokploy-vector swarm service on the Dokploy host (16 s on a cold rig,
//     for the image pull). An empty providerIds is a 400, a disabled provider
//     is a 400 "Select at least one enabled provider", and an id of another
//     organization is a 401. removeOnServer clears the selection and stops
//     the agent. telemetryProvider.remove strips the id from every selection
//     and applies the agent again. It is telemetry_provider_ids on
//     dokploy_web_server_settings. The selection of a remote server needs an
//     SSH connection to that server, so dokploy_server does not model it.
//
// Not modeled:
//
//   - serverSecurity (fail2ban, SSH settings, sessions of a remote server)
//     runs commands over SSH on a remote server. These are operations, not
//     stored configuration.
//   - transfer.start moves a service to another server as a subscription
//     with progress events. server_id stays RequiresReplace.
//   - backup.getDownloadUrl and listBackupFilesByBackupId, the account
//     deletion endpoints of Dokploy Cloud, settings.togglePanelPort (it can
//     close the port that this provider calls), and settings.updateTraefik.
//   - mounts.update gains expectedContent, the edit guard of the UI file
//     editor (censusExempt).
//   - dnsProvider gains an optional ovh zone; the dnsProvider surface stays
//     unmodeled by decision.
//   - The whitelabeling config gains six fields; the surface is not modeled.
//
// Changes that broke the v1.10.1 provider, fixed in this release:
//
//   - libsql.create requires dockerImage: an omitted key is an HTTP 400
//     "expected nonoptional, received undefined", although the zod schema
//     still declares the v0.24.32 default. The client sends that default.
//   - ai.one returns apiKey as "********" and ai.getAll leaves it out. An
//     ai.update with the mask keeps the stored key, and ai.testConnection
//     with the mask and an aiId tests the stored key. The resource keeps
//     api_key from the configuration, and the create lookup no longer
//     compares the key.
//   - domain.byApplicationId and domain.byComposeId answer HTTP 404 "Service
//     not found" for a deleted service (upstream b3cd3c50). ListAllDomains
//     skips such a service.
//   - notification.testTelegramConnection reports a failure for a bad bot
//     token; on v0.30.8 it reported success for any input.
//
// Other changes, checked: certificates.create no longer accepts
// certificatePath (the client never sent it), compose.delete defaults
// deleteVolumes to false (the client always sends it), libsql validates
// appName like the other engines (the provider seeds a valid one),
// ai.testConnection gains aiId, and the application and compose save*
// endpoints no longer reset the status to idle.
//
// # v0.30.10 census (probed 2026-10-24)
//
// The pin moved from v0.30.8 to v0.30.10 against a fresh v0.30.10 rig. The
// endpoint census is byte-identical to the v0.30.8 snapshot. The upstream
// v0.30.8...v0.30.10 compare agrees: it moves Node to 24.22.1 and fixes the
// tag overflow on the template cards. No API file changed. v0.30.9 has the
// same API.
//
// # v0.30.8 census (probed 2026-09-30)
//
// The pin moved from v0.30.7 to v0.30.8 against a fresh v0.30.8 rig. The
// endpoint census is byte-identical to the v0.30.7 snapshot. The upstream
// v0.30.7...v0.30.8 compare agrees: one commit, which loads the HubSpot chat
// widget in the Dokploy Cloud dashboard. No API file changed.
//
// # v1.7.0 records (probed 2026-09-19 on the same v0.30.7 rig)
//
// ## backup metadata (#71)
//
// The `metadata` jsonb of a backup record carries the credentials of a
// compose backup, and nothing else: packages/server/src/utils/backups/
// utils.ts (generateBackupCommand) reads metadata.<databaseType> for a
// compose backup and the parent record for a database backup. The shape per
// engine is postgres {databaseUser}, mariadb and mongo {databaseUser,
// databasePassword}, mysql {databaseRootPassword}; libsql has no compose
// dump. The request schema types the field as `unknown`, which is why the
// census listed it as untyped until this release.
//
// Probed live: backup.create without metadata answers 200 and stores null,
// which is the v1.6.0 shape, and backup.manualBackupCompose on that record
// answers HTTP 400 "Error running manual Compose backup": the dump command
// is undefined, so every run fails. backup.create with metadata stores the
// object, and backup.one returns it as stored, passwords in cleartext.
// backup.update replaces the object as a whole (a body with the mariadb key
// dropped a stored postgres key), null stores null, {} stores {}, and an
// absent key is the dialect A 400 "expected nonoptional, received
// undefined". So the resource sends the full object on every update, and a
// write-only secret with nothing new to send resends the stored value.
//
// # v1.8.0 records (probed 2026-09-30 on a v0.30.8 rig)
//
// ## The swarm columns (#69)
//
// Eleven JSON columns carry the Docker Swarm service specification:
// healthCheckSwarm, restartPolicySwarm, placementSwarm, updateConfigSwarm,
// rollbackConfigSwarm, modeSwarm, labelsSwarm, networkSwarm,
// endpointSpecSwarm, ulimitsSwarm, and stopGracePeriodSwarm. Dokploy v0.31.7
// adds a twelfth, logDriverSwarm, on all seven service types. The update
// endpoints of application, postgres, mysql, mariadb, mongo, and redis
// accept all eleven. libsql.update has ten: it has no ulimitsSwarm, and its
// read shape has none either. compose.update and compose.one have none of
// the eleven: compose.update answers 200 and ignores them, and compose.one
// does not return them. So the swarm block exists on seven resources, not on
// dokploy_compose.
//
// Every column is dialect B: an absent key keeps the stored value, and null
// clears it. A column that is unset reads back as null. The zod schema of
// each object rejects an unknown key ("Unrecognized key"). The keys are the
// Docker API keys in PascalCase:
//
//   - healthCheckSwarm: Test (string array), Interval, Timeout, StartPeriod,
//     Retries (numbers). All are optional.
//   - restartPolicySwarm: Condition (string), Delay, MaxAttempts, Window.
//   - placementSwarm: Constraints (string array), Preferences (array of
//     {Spread: {SpreadDescriptor}}), MaxReplicas, Platforms (array of
//     {Architecture, OS}; both are required).
//   - updateConfigSwarm and rollbackConfigSwarm: Parallelism and Order are
//     required when the object is present; Delay, FailureAction, Monitor,
//     and MaxFailureRatio are optional.
//   - modeSwarm: Replicated {Replicas}, Global {}, ReplicatedJob
//     {MaxConcurrent, TotalCompletions}, GlobalJob {}.
//   - labelsSwarm: an object of string values. networkSwarm: an array of
//     {Target, Aliases, DriverOpts}. endpointSpecSwarm: {Mode, Ports}, where a
//     port has Protocol, TargetPort, PublishedPort, and PublishMode.
//   - ulimitsSwarm: an array of {Name, Soft, Hard}; all three are required.
//   - stopGracePeriodSwarm: a number.
//
// The enum-like strings (Condition, Mode, Protocol, PublishMode, Order,
// FailureAction) have no enum in the zod schema: the server stores any
// string, and Docker rejects a wrong value only at deploy time. The
// provider validates them with the Docker values. Every duration is in
// nanoseconds. An empty object, an empty array, and an empty label object
// are stored as given and read back as given, so they differ from null.
// stopGracePeriodSwarm accepts 5000000000000000000 without an error.
//
// The update endpoints do not deploy. A change reaches the swarm service at
// the next deploy: a deploy of an application with modeSwarm
// {Replicated: {Replicas: 2}} gave a replicated service with 2/2 tasks, and
// updateConfigSwarm, restartPolicySwarm, ulimitsSwarm, stopGracePeriodSwarm,
// labelsSwarm (on the container spec), and healthCheckSwarm appeared in
// `docker service inspect`.
//
// ## replicas and modeSwarm
//
// The replicas column and modeSwarm both describe the task count. Probed
// with replicas 3 and modeSwarm {Replicated: {Replicas: 2}}: the deploy gave
// a replicated service with 2 tasks, so modeSwarm wins. With modeSwarm
// {} or {Replicated: {}} and replicas 3 the service ran with 1 replica, so
// an empty mode also hides the replicas column. With modeSwarm null the
// service ran with replicas 3. Docker cannot change the mode of a service
// that exists: a change from replicated to {Global: {}} left the service
// replicated. The provider therefore rejects a configuration that sets both
// `replicas` and `swarm.mode`.
//
// ## verify_connection on eighteen test endpoints (#67)
//
// Every test endpoint is a POST. Success is HTTP 200 with the body `true`.
// Failure is HTTP 400 with {"message": ...} for every endpoint probed, and
// HTTP 404 "Gitea Provider not found" for an unknown gitea id (gitlab and
// bitbucket answer HTTP 400 "... Provider not found" for an unknown id). The
// zod schema ignores a key that it does not know, so the create request of a
// resource, with its name and event flags, is a valid body.
//
// Body takes the credentials (the provider calls these before the write):
// registry.testRegistry {registryType "cloud", registryUrl, username,
// password}; destination.testConnection {name, provider, accessKey,
// secretAccessKey, bucket, region, endpoint}; ai.testConnection {apiUrl,
// apiKey, model}; and the twelve notification tests, which need the
// channel fields of the create request: slack {webhookUrl, channel},
// discord {webhookUrl}, telegram {botToken, chatId, messageThreadId},
// email {smtpServer, smtpPort, username, password, toAddresses,
// fromAddress}, resend {apiKey, fromAddress, toAddresses}, gotify
// {serverUrl, appToken, priority}, ntfy {serverUrl, topic, accessToken,
// priority}, mattermost, lark and teams {webhookUrl}, pushover {userKey,
// apiToken, priority}, custom {endpoint}. The endpoint names are
// notification.test<Channel>Connection.
//
// Body takes the id of a stored record (the provider calls these after the
// write): gitlab.testConnection {gitlabId}, bitbucket.testConnection
// {bitbucketId}, gitea.testConnection {giteaId}. A record that exists but
// cannot connect answers HTTP 400: gitlab "fetch failed" (unreachable URL),
// bitbucket "Failed to fetch repositories: Service Unavailable", gitea "No
// access token available. Please authorize with Gitea." A gitea record has
// an access token only after a person authorizes the OAuth2 application in
// the Dokploy UI, so a test right after the create always fails.
//
// Failure shapes probed: registry "Command failed with code 1. Stderr: Error
// response from daemon: Get ... denied: denied" (wrong login) and "...
// connection refused" (unreachable host); destination "Command execution
// failed: Command failed: rclone ls --s3-access-key-id=... --s3-secret-
// access-key=..." (the message holds both credentials in cleartext, so the
// provider redacts them); ai "Failed after 3 attempts. Last error: Cannot
// connect to API: bad port" (about six seconds); notification "Failed to send
// slack notification fetch failed" (the same shape for discord and teams),
// "fetch failed" (custom), "Error testing the
// notification" (gotify, mattermost, pushover, with "...: fetch failed" for
// ntfy), "Failed to send email notification connect ECONNREFUSED" (email),
// and "Failed to send Resend notification API key is invalid".
//
// Every notification test sends a real message to the channel, so the
// attribute description says so. Two tests cannot fail: telegram answers
// `true` for a bot token that Telegram rejects, and lark answers `true` for
// a webhook URL that it cannot reach. The docs of those two say so.
//
// The endpoints not in scope: github.testConnection, dnsProvider.
// testConnection, domain.validateDomain, registry.testRegistryById.
//
// # v1.8.0 records: data source lookups (probed 2026-09-30 on a v0.30.8 rig)
//
// ## Listing the children of a service (#66)
//
// Only schedule.list and volumeBackups.list are list endpoints. Both need
// the parent id (`id`) and the parent type (`scheduleType` or
// `volumeBackupType`), and both answer [] for an unknown id of a type that
// exists. schedule.list answers 404 "Server not found" for an unknown server
// id. A mount, a backup, a port, a redirect, and a security record have no
// list endpoint. The read of the parent embeds them:
//
//	application.one    mounts, ports, redirects, security
//	postgres.one       mounts, backups (and the same for the other engines)
//	compose.one        mounts, backups
//
// A new postgres service already embeds one mount, the data volume that
// Dokploy creates for it. The embedded mount and backup objects carry the
// same fields as mounts.one and backup.one. So a data source finds a child
// in the embedded array, and it never takes the first of many matches.
//
// Names repeat for mounts (mount path), backups (prefix), schedules and
// volume backups (name), ports (published port with tcp and udp), and
// redirects (regex). A security record is the exception: security.create
// answers HTTP 400 "Failed query: insert into security" for a second record
// with the same username on one application.
//
// ## Notifications and AI
//
// notification.all returns the channel block of every record (slackId,
// webhookUrl, and so on), so a lookup by name needs no second read. The
// block of a channel other than the record type is absent. ai.getAll returns
// apiKey in cleartext; the data source drops it. A notification lookup by id
// checks notificationType, because notification.one answers any channel.
//
// ## web-server backup (#68)
//
// Probed live against the rig (v0.30.8, 2026-09-30).
//
// The web-server backup is backup.create with databaseType "web-server" and
// backupType "database". It has no parent column: postgresId, mysqlId and
// the others stay null. The required keys are schedule, prefix,
// destinationId, database (one character or more, the provider sends
// "dokploy"), databaseType and backupType. enabled, keepLatestCount and
// includeEncryptionKey are optional, with the same defaults as a database
// backup: enabled and keepLatestCount store null, includeEncryptionKey
// stores true.
//
// The record needs the owner in `userId`. backup.create without it answers
// HTTP 200 with a null and stores a record with a null userId. No endpoint
// lists that record, so the record is lost. user.session returns the id of
// the user that owns the API key.
//
// The response of backup.create is a literal null, as for a database backup.
// user.getBackups returns the user record with a `backups` array of the
// web-server backups, and createAndLocate finds the new id with a diff of
// that array. backup.one reads a record by id and answers 404 for a missing
// id. There is no list endpoint.
//
// More than one web-server backup can exist for a user: a second
// backup.create with a different prefix answers 200 and adds a record.
//
// backup.update is DIALECT A and accepts the same body as for a database
// backup (UpdateBackupRequest, databaseType "web-server"). A partial body
// answers 400. An explicit null clears enabled and keepLatestCount, and
// userId stays unchanged. backup.remove deletes the record and answers 200
// with the removed record. The backup.manualBackupWebServer endpoint runs
// one backup on demand. The provider does not call it.
//
// ## web server settings
//
// Probed live against the rig (v0.30.8, 2026-10-02).
//
// settings.getWebServerSettings returns the one webServerSettings row of the
// Dokploy host. Each group of columns has its own write endpoint, and every
// endpoint answers 200:
//
//   - settings.assignDomainServer writes host, certificateType, https and
//     letsEncryptEmail, and rewrites the Traefik route of the dashboard.
//     host and certificateType are required; host rejects null, so "" clears
//     it. https and letsEncryptEmail are dialect B: an absent key keeps the
//     stored value, and null clears letsEncryptEmail.
//   - settings.updateServerIp requires serverIp, rejects null, and stores "".
//   - settings.updateLogCleanup requires cronExpression. null stops the
//     access-log cleanup and stores null. The server stores any string,
//     "not a cron" too. Since v0.32.0 it accepts only a valid cron
//     expression, "" or null.
//   - settings.updateDockerCleanup without serverId writes the host column.
//   - settings.updateBuildsConcurrency takes 1 to 100.
//
// The row has no delete endpoint. Dokploy Cloud returns null for the row.
//
// ## patch
//
// Probed live against the rig (v0.30.8, 2026-10-02).
//
// A patch is a file change that Dokploy applies to the repository of an
// application or a compose service before the build. patch.create takes
// applicationId or composeId (a null for the other is accepted; neither is
// an HTTP 400), filePath, content, and an optional type (create, update or
// delete; default update). It returns the record. It stores enabled = true
// whatever the body says. A second patch for the same filePath on one
// parent fails with an HTTP 500 from the database constraint.
//
// patch.update is DIALECT B: an absent key keeps the stored value, content
// rejects null and stores "". updatePatch appends "\n" to a non-empty
// content that does not end with one; patch.create stores the content as it
// is. A parent key on patch.update is accepted and ignored. patch.one and
// patch.delete answer 404 for a missing id. patch.byEntityId lists the
// patches of one parent.
//
// ## move (v1.9.0)
//
// Probed live against the rig (v0.30.8, 2026-10-02). application.move,
// compose.move, libsql.move and the five engine .move endpoints take
// {<router>Id, targetEnvironmentId} and set only the environmentId column.
// A deployed postgres kept its Docker service id and its running task
// across a move, and nothing deployed. The environment can belong to
// another project. MoveService covers all eight endpoints.
