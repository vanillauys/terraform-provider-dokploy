package client

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// The census closes a gap no amount of reading this package can close.
//
// A request struct that carries a WRONG VALUE is visible in the source. A
// request struct that is MISSING A FIELD ENTIRELY is not: there is nothing
// to read. On a dialect A endpoint every key is transmitted on every call,
// so a field this client does not model is a field the server resets to its
// schema default on every apply — silently, with an HTTP 200. That is how
// watchPaths, buildSecrets, enableSubmodules, isStaticSpa and triggerType
// all came to be overwritten on every `terraform apply` without a single
// test going red.
//
// testdata/endpoint-fields.json is the server's own account of what each
// endpoint accepts, distilled from the OpenAPI document Dokploy serves at
// GET /api/trpc/settings.getOpenApiDocument (the document is real and
// complete for REQUEST bodies; its 200-response schemas are all empty
// objects, which is why this package is still hand-written — see doc.go).
//
// Regenerate it against a rig whenever the pinned Dokploy version moves:
//
//	eval "$(./acceptance/bootstrap.sh)"
//	curl -sS -H "x-api-key: $DOKPLOY_API_KEY" \
//	  "$DOKPLOY_ENDPOINT/api/trpc/settings.getOpenApiDocument" \
//	| python3 -c '
//	import json,sys
//	spec=json.load(sys.stdin)["result"]["data"]["json"]
//	out={}
//	for path,ops in spec["paths"].items():
//	    name=path.strip("/").split("/")[-1]
//	    for op in ops.values():
//	        s=op.get("requestBody",{}).get("content",{}).get("application/json",{}).get("schema",{})
//	        if s.get("properties"):
//	            out[name]={"fields":sorted(s["properties"]),"required":sorted(s.get("required",[]))}
//	json.dump(dict(sorted(out.items())),sys.stdout,indent=1)
//	' > internal/client/testdata/endpoint-fields.json
//
// Snapshot taken against Dokploy v0.32.1 on 2026-12-30. Against the v0.32.0
// snapshot, application.update, application.saveGithubProvider and
// compose.update gain triggerTags, and schedule.create and schedule.update
// gain the six database id columns. See doc.go "# v0.32.1 census".
//
// The v0.32.0 snapshot of 2026-12-24: against the
// v0.31.13 snapshot it adds mcp.updateSettings, mcp.revokeConnection,
// previewDeployment.create and deploy, and the resourceLimitProfile
// endpoints. The notification endpoints gain projectIds, user.createApiKey
// gains access, and application.update gains previewIsolatedVolumes and drops
// title, subtitle and enabled. certificates.create drops autoRenew, the
// schedule and server endpoints drop description, and the gitea endpoints
// drop lastAuthenticatedAt. See doc.go "# v0.32.0 census".
//
// The v0.31.13 snapshot of 2026-12-21: against the v0.31.12 snapshot it adds the azureDevops endpoints,
// application.saveAzureDevopsProvider, settings.updateS3EnvAuth and
// gitProvider.updateRepositoryExclusions, and drops
// notification.receiveNotification. application.update and compose.update
// gain the azureDevops columns, destination.create, update and
// testConnection no longer require the keys, and the two setupMonitoring
// endpoints take agentConfig. See doc.go "# v0.31.13 census".
//
// The v0.31.11 snapshot of 2026-12-11; a fresh v0.31.12
// rig on 2026-12-15 gave the same bytes. See doc.go "# v0.31.12 census".
// Against the v0.31.9 snapshot it adds organization.updateSignInRequirement,
// which UpdateSignInRequirementRequest models. See doc.go "# v0.31.11 census".
//
// The v0.31.9 snapshot of 2026-12-09: against the v0.31.8
// snapshot it adds project.reassign, which ReassignRequest models, and
// settings.fixCertificateConflicts. See doc.go "# v0.31.9 census".
//
// The v0.31.8 snapshot of 2026-12-04: against the v0.31.7
// snapshot it adds application.setHighAvailability and
// application.rebalanceHighAvailability, and destination.create, update and
// testConnection gain encryptionEnabled and encryptionKey. See doc.go
// "# v0.31.8 census".
//
// The v0.31.7 snapshot of 2026-12-02: against the v0.31.6
// snapshot it adds the cloudServer endpoints (Dokploy Cloud only) and drops
// stripe.startFreeTrial. application.update and the six engine .update
// endpoints gain logDriverSwarm, which the Swarm struct models. See doc.go
// "# v0.31.7 census".
//
// The v0.31.6 snapshot of 2026-12-01: against the v0.31.4
// snapshot it adds forwardAuth.setAllowlist,
// organization.updateSensitiveActionVerification, ownershipTransfer.create
// and sensitiveAction.verifyPassword. application.update and the five
// engine .update endpoints gain shmSize, and the custom role endpoints gain
// allowedDomains and requireHttps. See doc.go "# v0.31.6 census".
//
// The v0.31.4 snapshot of 2026-11-17: against the v0.31.2
// snapshot it adds the sandbox endpoints, forwardAuth.setPreviewEnabled and
// project.saveOnboardingStep. server.generateConnectCommand gains onboarding
// and stripe.createCheckoutSession gains fromOnboarding. registry.update
// loses organizationId and createdAt. See doc.go "# v0.31.4 census".
//
// The v0.31.2 snapshot of 2026-11-15: against the v0.31.0
// snapshot it adds projectExportImport.export, importPreview and import and
// server.generateConnectCommand. Many endpoints lose request fields: every
// service update loses environmentId, mounts.update loses its parent
// columns, project.update, environment.update and user.update lose their
// server-managed fields, and schedule and volume backup writes lose appName.
// See doc.go "# v0.31.2 census".
//
// The v0.31.0 snapshot of 2026-11-05: against the v0.30.10
// snapshot it adds the telemetryProvider, serverSecurity, and account
// deletion endpoints, backup.getDownloadUrl, settings.togglePanelPort and
// settings.updateTraefik. backup.create and backup.update gain customName,
// compose.update gains pullImages, mounts.update gains expectedContent, and
// ai.testConnection gains aiId. certificates.create no longer accepts
// certificatePath, and compose.delete no longer requires deleteVolumes. See
// doc.go "# v0.31.0 census".
//
// The v0.30.10 snapshot of 2026-10-24 is byte-identical
// to the v0.30.8 snapshot of 2026-09-30, which is byte-identical to the
// v0.30.7 snapshot of 2026-09-19. That snapshot differs from the
// v0.30.6 snapshot of 2026-09-10 in one entry: the new stripe.startFreeTrial
// endpoint (Dokploy Cloud billing, not a self-hosted feature). No endpoint
// this client sends to gained or lost a request field. The v0.30.6 snapshot
// was byte-identical to the v0.30.5 snapshot of 2026-09-04.

// endpointStructs maps a Dokploy write endpoint to the request struct this
// package sends to it. Every endpoint whose absent keys are load-bearing —
// all of dialect A, and dialect B wherever a field must be clearable —
// belongs here. Adding an endpoint to the client without adding it here is
// exactly the gap this table exists to close.
var endpointStructs = map[string]any{
	"application.saveGithubProvider":    SaveGithubProviderRequest{},
	"application.saveGitProvider":       SaveGitProviderRequest{},
	"application.saveDockerProvider":    SaveDockerProviderRequest{},
	"application.saveGitlabProvider":    SaveGitlabProviderRequest{},
	"application.saveBitbucketProvider": SaveBitbucketProviderRequest{},
	"application.saveGiteaProvider":     SaveGiteaProviderRequest{},
	"application.saveBuildType":         SaveBuildTypeRequest{},
	"application.saveEnvironment":       SaveApplicationEnvironmentRequest{},
	"mounts.create":                     CreateMountRequest{},
	"mounts.update":                     UpdateMountRequest{},
	"port.create":                       CreatePortRequest{},
	"port.update":                       UpdatePortRequest{},
	"redirects.create":                  CreateRedirectRequest{},
	"redirects.update":                  UpdateRedirectRequest{},
	"security.create":                   CreateSecurityRequest{},
	"security.update":                   UpdateSecurityRequest{},
	"destination.create":                CreateDestinationRequest{},
	"destination.update":                UpdateDestinationRequest{},
	"schedule.create":                   CreateScheduleRequest{},
	"schedule.update":                   UpdateScheduleRequest{},
	"volumeBackups.create":              CreateVolumeBackupRequest{},
	"volumeBackups.update":              UpdateVolumeBackupRequest{},
	"backup.create":                     CreateBackupRequest{},
	"backup.update":                     UpdateBackupRequest{},
	"compose.create":                    CreateComposeRequest{},
	"compose.update":                    UpdateComposeRequest{},
	"compose.saveEnvironment":           SaveComposeEnvironmentRequest{},
	"libsql.create":                     CreateLibsqlRequest{},
	"libsql.update":                     UpdateLibsqlRequest{},
	"libsql.saveExternalPorts":          saveLibsqlExternalPortsShape{},
	"libsql.saveEnvironment":            saveLibsqlEnvironmentShape{},
	"network.create":                    CreateNetworkRequest{},
	"vaultProvider.create":              CreateVaultProviderRequest{},
	"vaultProvider.update":              UpdateVaultProviderRequest{},
	"vaultProvider.testConnection":      TestVaultConnectionRequest{},
	"sshKey.create":                     CreateSSHKeyRequest{},
	"sshKey.update":                     UpdateSSHKeyRequest{},
	"server.create":                     CreateServerRequest{},
	"server.update":                     UpdateServerRequest{},
	"server.updateBuildsConcurrency":    UpdateBuildsConcurrencyRequest{},
	"tag.create":                        CreateTagRequest{},
	"tag.update":                        UpdateTagRequest{},
	"tag.bulkAssign":                    BulkAssignTagsRequest{},
	"project.reassign":                  ReassignRequest{},
	"settings.assignDomainServer":       AssignWebServerDomainRequest{},
	"gitProvider.toggleShare":           ToggleGitProviderShareRequest{},
	"patch.create":                      CreatePatchRequest{},
	"patch.update":                      UpdatePatchRequest{},
	"previewDeployment.create":          CreatePreviewDeploymentRequest{},
	"settings.updateServerIp":           UpdateWebServerIPRequest{},
	"settings.updateLogCleanup":         UpdateLogCleanupRequest{},
	"settings.updateDockerCleanup":      UpdateWebServerDockerCleanupRequest{},
	"settings.updateBuildsConcurrency":  UpdateWebServerBuildsConcurrencyRequest{},
	"settings.updateS3EnvAuth":          UpdateS3EnvAuthRequest{},
	"mcp.updateSettings":                UpdateMCPSettingsRequest{},
	"compose.deploy":                    DeployComposeRequest{},
	"certificates.create":               CreateCertificateRequest{},
	"certificates.update":               UpdateCertificateRequest{},
	"telemetryProvider.create":          CreateTelemetryProviderRequest{},
	"telemetryProvider.update":          UpdateTelemetryProviderRequest{},
	"ai.create":                         CreateAIRequest{},
	"ai.update":                         UpdateAIRequest{},
	"registry.create":                   CreateRegistryRequest{},
	"registry.update":                   UpdateRegistryRequest{},
	"gitlab.create":                     CreateGitlabRequest{},
	"gitlab.update":                     UpdateGitlabRequest{},
	"bitbucket.create":                  CreateBitbucketRequest{},
	"bitbucket.update":                  UpdateBitbucketRequest{},
	"gitea.create":                      CreateGiteaRequest{},
	"gitea.update":                      UpdateGiteaRequest{},
	"azureDevops.create":                CreateAzureDevopsRequest{},
	"azureDevops.update":                UpdateAzureDevopsRequest{},
	"notification.createSlack":          CreateSlackNotificationRequest{},
	"notification.updateSlack":          UpdateSlackNotificationRequest{},
	"notification.createTelegram":       CreateTelegramNotificationRequest{},
	"notification.updateTelegram":       UpdateTelegramNotificationRequest{},
	"notification.createDiscord":        CreateDiscordNotificationRequest{},
	"notification.updateDiscord":        UpdateDiscordNotificationRequest{},
	"notification.createEmail":          CreateEmailNotificationRequest{},
	"notification.updateEmail":          UpdateEmailNotificationRequest{},
	"notification.createResend":         CreateResendNotificationRequest{},
	"notification.updateResend":         UpdateResendNotificationRequest{},
	"notification.createGotify":         CreateGotifyNotificationRequest{},
	"notification.updateGotify":         UpdateGotifyNotificationRequest{},
	"notification.createNtfy":           CreateNtfyNotificationRequest{},
	"notification.updateNtfy":           UpdateNtfyNotificationRequest{},
	"notification.createMattermost":     CreateMattermostNotificationRequest{},
	"notification.updateMattermost":     UpdateMattermostNotificationRequest{},
	"notification.createCustom":         CreateCustomNotificationRequest{},
	"notification.updateCustom":         UpdateCustomNotificationRequest{},
	"notification.createLark":           CreateLarkNotificationRequest{},
	"notification.updateLark":           UpdateLarkNotificationRequest{},
	"notification.createPushover":       CreatePushoverNotificationRequest{},
	"notification.updatePushover":       UpdatePushoverNotificationRequest{},
	"notification.createTeams":          CreateTeamsNotificationRequest{},
	"notification.updateTeams":          UpdateTeamsNotificationRequest{},
	"organization.create":               CreateOrganizationRequest{},
	"organization.update":               UpdateOrganizationRequest{},
	"user.createUserWithCredentials":    CreateUserRequest{},
	"user.assignPermissions":            AssignPermissionsRequest{},
	"user.createApiKey":                 CreateAPIKeyRequest{},

	// Dialect B endpoints (an absent key keeps the stored value). An
	// unmodelled field here is not reset on apply, only unmanageable - but
	// nothing flagged it either, so a Dokploy release could add a field and
	// the provider would never notice (#51, T1). Every field the server
	// accepts is now either on the struct or listed in censusExempt with
	// the reason it stays out.
	"project.create":     CreateProjectRequest{},
	"project.update":     UpdateProjectRequest{},
	"environment.create": CreateEnvironmentRequest{},
	"environment.update": UpdateEnvironmentRequest{},
	"domain.create":      CreateDomainRequest{},
	"domain.update":      UpdateDomainRequest{},
	"application.create": CreateApplicationRequest{},
	"application.update": UpdateApplicationRequest{},
	"postgres.create":    CreatePostgresRequest{},
	"postgres.update":    UpdatePostgresRequest{},
	"mysql.create":       CreateMysqlRequest{},
	"mysql.update":       UpdateMysqlRequest{},
	"mariadb.create":     CreateMariadbRequest{},
	"mariadb.update":     UpdateMariadbRequest{},
	"mongo.create":       CreateMongoRequest{},
	"mongo.update":       UpdateMongoRequest{},
	"redis.create":       CreateRedisRequest{},
	"redis.update":       UpdateRedisRequest{},

	"organization.updateSignInRequirement": UpdateSignInRequirementRequest{},
	"application.saveAzureDevopsProvider":  SaveAzureDevopsProviderRequest{},
}

// inEndpointStructs reports whether a request struct is registered above.
// blind_field_test.go uses it to require that every dialect A request is
// censused against the server's own field list.
func inEndpointStructs(typ reflect.Type) bool {
	for _, v := range endpointStructs {
		if reflect.TypeOf(v) == typ {
			return true
		}
	}
	return false
}

// censusExempt lists endpoint fields this client deliberately does not send,
// each with the reason. An entry here is a decision on the record rather
// than a silent omission — which is the whole point of the census. Never add
// one to quiet a failure you have not understood.
//
// Keep this list as short as you can: an exemption is a field the server
// accepts and this provider silently ignores. Wave-3 task 1 parked five
// application fields here as written-down debt and task 3 modelled all five,
// so the only entries left are ones where NOT sending the field is the
// correct behaviour rather than a gap.
var censusExempt = map[string]map[string]string{
	// v0.31.1 cut mounts.update down to the mount fields: it no longer
	// accepts a parent column, so a retarget through it is impossible.
	"mounts.update": {
		"expectedContent": "v0.31.0 edit guard of the UI file editor; the provider sends the full content",
	},
	// destination.create/update accept serverId, but destination.one and
	// destination.all never return it (verified live, v0.29.13,
	// 2026-07-28). A write-only field cannot round-trip: state would hold a
	// value Read can never confirm, so either the attribute lies or every
	// plan shows a diff. Exposing it needs a read path first.
	"destination.create": {"serverId": "destination.one does not return it; a write-only field cannot round-trip"},
	"destination.update": {
		"serverId":      "destination.one does not return it; a write-only field cannot round-trip",
		"encryptionKey": "v0.31.8 refuses a change of a stored key; encryption_key is RequiresReplace, so only destination.create sends it",
	},
	// schedule.update accepts the parent columns but sets one without
	// clearing the others, so a retarget leaves two parents on the record.
	// schedule_type and service_id are RequiresReplace instead.
	"schedule.update": mergeExemptions(
		map[string]string{"createdAt": "server-generated; not user configuration"},
		sameReason("parent is RequiresReplace; schedule.update corrupts on retarget",
			"applicationId", "composeId", "serverId",
			"postgresId", "mysqlId", "mariadbId", "mongoId", "redisId", "libsqlId",
		),
	),
	"schedule.create": {
		"createdAt":  "server-generated; not user configuration",
		"scheduleId": "server-generated; the create endpoint assigns it",
	},
	// volumeBackups.update accepts serviceType and every parent column, and
	// retargeting through it leaves the record with two parents -- verified
	// live, see UpdateVolumeBackupRequest. RequiresReplace instead.
	"volumeBackups.update": {
		"serviceType":   "parent is RequiresReplace; volumeBackups.update corrupts on retarget",
		"applicationId": "parent is RequiresReplace; volumeBackups.update corrupts on retarget",
		"composeId":     "parent is RequiresReplace; volumeBackups.update corrupts on retarget",
		"postgresId":    "parent is RequiresReplace; volumeBackups.update corrupts on retarget",
		"mysqlId":       "parent is RequiresReplace; volumeBackups.update corrupts on retarget",
		"mariadbId":     "parent is RequiresReplace; volumeBackups.update corrupts on retarget",
		"mongoId":       "parent is RequiresReplace; volumeBackups.update corrupts on retarget",
		"redisId":       "parent is RequiresReplace; volumeBackups.update corrupts on retarget",
		"libsqlId":      "parent is RequiresReplace; volumeBackups.update corrupts on retarget",
		"createdAt":     "server-generated; not user configuration",
	},
	"volumeBackups.create": {
		"createdAt": "server-generated; not user configuration",
	},
	"backup.create": {
		"userId": "implied by the API key; the server assigns it",
	},
	// compose.update is dialect B, not A, so an unmodelled field is merely
	// unmanageable here - it is NOT reset on every apply, verified live
	// (v0.29.13, 2026-07-29) by setting thirteen fields away from their
	// defaults and issuing an update carrying only composeId and name. The
	// gitlab, bitbucket and gitea columns are modelled since phase 2.
	"compose.update": {
		"isolatedDeployment":        "deprecated upstream since v0.30.0; service_networks replaces it",
		"isolatedDeploymentsVolume": "deprecated upstream since v0.30.0; service_networks replaces it",

		"appName":       "server-generated; RequiresReplace on the resource, never updated",
		"createdAt":     "server-generated; not user configuration",
		"refreshToken":  "server-generated webhook token; rotating it is an imperative operation",
		"composeStatus": "server-mutable status; a deploy moves it, Terraform must not write it",
		"env":           "set through compose.saveEnvironment, which is the endpoint the Dokploy UI uses",
		"createEnvFile": "set through compose.saveEnvironment, which is the endpoint the Dokploy UI uses - same split as env",
	},
	// compose.create accepts sourceType since v0.30.0, but the resource sets
	// the source through the follow-up compose.update it already issues on
	// every create (Create's doc comment in resources/compose/resource.go).
	// Sending it twice would add a second writer for the same column.
	"compose.create": {
		"sourceType": "source is set by the follow-up compose.update the resource always issues on create",
	},
	// libsql.update is similar to compose.update: the endpoint accepts more
	// fields than this client models. The
	// externalAdminPort, externalGRPCPort, externalPort are managed through a
	// separate endpoint (libsql.saveExternalPorts, like compose.saveEnvironment
	// handles env).
	"libsql.update": {
		"appName":           "server-generated (suffixed for uniqueness on every create); Computed-only on the resource, so no config path exists to change it and libsql.update never needs to send it",
		"applicationStatus": "server-mutable status; a deploy moves it, Terraform must not write it",
		"createdAt":         "server-generated; not user configuration",
		"env":               "set through libsql.saveEnvironment, which is the endpoint the Dokploy UI uses",
		"externalAdminPort": "managed through libsql.saveExternalPorts, not in the primary update endpoint",
		"externalGRPCPort":  "managed through libsql.saveExternalPorts, not in the primary update endpoint",
		"externalPort":      "managed through libsql.saveExternalPorts, not in the primary update endpoint",
	},
	// Phase 2 records (probed 2026-09-05; see doc.go "Phase 2 records").
	"sshKey.update": {
		"lastUsedAt": "server-managed; the server rewrites it whenever a remote server uses the key",
	},
	"certificates.create": {
		"certificateId": "server-generated; the create endpoint assigns it",
	},
	"ai.update": {
		"createdAt": "server-generated; not user configuration",
	},
	// registry.create/update accept serverId, but registry.one and
	// registry.all never return it (probed live, v0.30.5, 2026-09-05). A
	// write-only field cannot round-trip, the same reasoning as
	// destination.serverId.
	"registry.create": {
		"serverId": "registry.one does not return it; a write-only field cannot round-trip",
	},
	// tag.update echoes the read-only columns of the record (#63, v1.6.0).
	"tag.update": {
		"createdAt":      "server-generated; not user configuration",
		"organizationId": "implied by the API key's organization",
	},
	// settings.updateDockerCleanup with a serverId targets a remote server;
	// dokploy_server sets that column through server.update.
	"settings.updateDockerCleanup": {
		"serverId": "dokploy_web_server_settings targets the Dokploy host; dokploy_server writes the remote-server column through server.update",
	},
	// patch.create stores enabled = true whatever the body says; the
	// resource writes enabled through patch.update.
	"patch.create": {
		"enabled": "patch.create stores true whatever the body says; the resource sets it through patch.update",
	},
	"patch.update": {
		"createdAt": "server-generated; not user configuration",
		"updatedAt": "server-generated; the server rewrites it on every update",
	},
	"registry.update": {
		"serverId": "registry.one does not return it; a write-only field cannot round-trip",
	},
	// The git provider records. The OAuth handshake fields (accessToken,
	// refreshToken, expiresAt, lastAuthenticatedAt, giteaUsername) are
	// written by the browser flow, never by configuration.
	"gitlab.create": {
		"gitProviderId": "server-generated; the create endpoint assigns it",
	},
	"bitbucket.create": {
		"bitbucketId":   "server-generated; the create endpoint assigns it",
		"gitProviderId": "server-generated; the create endpoint assigns it",
	},
	"bitbucket.update": {
		"organizationId": "implied by the API key's organization",
	},
	"gitea.create": {
		"gitProviderId":       "server-generated; the create endpoint assigns it",
		"giteaId":             "server-generated; the create endpoint assigns it",
		"accessToken":         "written by the OAuth handshake in the browser, never by configuration",
		"refreshToken":        "written by the OAuth handshake in the browser, never by configuration",
		"expiresAt":           "written by the OAuth handshake in the browser, never by configuration",
		"giteaUsername":       "written by the OAuth handshake in the browser, never by configuration",
		"organizationName":    "gitea.one does not return it; a write-only field cannot round-trip",
	},
	"gitea.update": {
		"accessToken":         "written by the OAuth handshake in the browser, never by configuration",
		"refreshToken":        "written by the OAuth handshake in the browser, never by configuration",
		"expiresAt":           "written by the OAuth handshake in the browser, never by configuration",
		"giteaUsername":       "written by the OAuth handshake in the browser, never by configuration",
		"organizationName":    "gitea.one does not return it; a write-only field cannot round-trip",
	},
	// Every notification.update<Type> accepts organizationId.
	"notification.updateSlack":      {"organizationId": "implied by the API key's organization"},
	"notification.updateTelegram":   {"organizationId": "implied by the API key's organization"},
	"notification.updateDiscord":    {"organizationId": "implied by the API key's organization"},
	"notification.updateEmail":      {"organizationId": "implied by the API key's organization"},
	"notification.updateResend":     {"organizationId": "implied by the API key's organization"},
	"notification.updateGotify":     {"organizationId": "implied by the API key's organization"},
	"notification.updateNtfy":       {"organizationId": "implied by the API key's organization"},
	"notification.updateMattermost": {"organizationId": "implied by the API key's organization"},
	"notification.updateCustom":     {"organizationId": "implied by the API key's organization"},
	"notification.updateLark":       {"organizationId": "implied by the API key's organization"},
	"notification.updatePushover":   {"organizationId": "implied by the API key's organization"},
	"notification.updateTeams":      {"organizationId": "implied by the API key's organization"},
	// Dialect B endpoints (#51, T1). The engine .update endpoints share one
	// list, built by databaseUpdateExemptions below.
	"postgres.update": databaseUpdateExemptions("postgres", "databaseName", "databaseUser"),
	"mysql.update":    databaseUpdateExemptions("mysql", "databaseName", "databaseUser"),
	"mariadb.update":  databaseUpdateExemptions("mariadb", "databaseName", "databaseUser"),
	"mongo.update":    databaseUpdateExemptions("mongo", "databaseUser"),
	"redis.update":    databaseUpdateExemptions("redis"),
	"compose.deploy": {
		"title":       "title of the deployment log entry; not configuration",
		"description": "description of the deployment log entry; not configuration",
	},
	"domain.create": {
		"middlewares":         "Traefik middlewares; the Traefik surface is out of scope like the Traefik files (settings router)",
		"previewDeploymentId": "the parent of a preview deployment domain; preview deployment records are imperative (previewDeployment.* endpoints), not managed",
	},
	"domain.update": {
		"middlewares": "Traefik middlewares; the Traefik surface is out of scope like the Traefik files (settings router)",
	},
	// application.create accepts sourceType since v0.30.0; the resource sets
	// the source through the save*Provider call it always issues after
	// create, the same split as compose.create.
	"application.create": {
		"sourceType": "source is set by the application.save*Provider call the resource always issues on create",
	},
	// application.update accepts nearly every column. The resource writes
	// the source, build and env groups through the dialect A save* endpoints
	// (the ones the Dokploy UI uses), so they stay off this struct on
	// purpose; the rest are server-managed, RequiresReplace, or unmodelled
	// feature groups with an issue.
	"application.update": mergeExemptions(
		map[string]string{
			"appName":           "server-generated; RequiresReplace on the resource, never updated",
			"applicationStatus": "server-mutable status; a deploy moves it, Terraform must not write it",
			"createdAt":         "server-generated; not user configuration",
			"refreshToken":      "server-generated webhook token; rotating it is an imperative operation",
			"shmSize":           shmSizeReason,
		},
		sameReason("set through the application.save*Provider endpoints (dialect A), which the Dokploy UI uses",
			"sourceType", "triggerType", "triggerTags", "watchPaths", "enableSubmodules",
			"repository", "owner", "branch", "buildPath", "githubId",
			"gitlabId", "gitlabProjectId", "gitlabRepository", "gitlabOwner", "gitlabBranch", "gitlabBuildPath", "gitlabPathNamespace",
			"bitbucketId", "bitbucketRepository", "bitbucketOwner", "bitbucketBranch", "bitbucketBuildPath", "bitbucketRepositorySlug",
			"giteaId", "giteaRepository", "giteaOwner", "giteaBranch", "giteaBuildPath",
			"azureDevopsId", "azureDevopsProject", "azureDevopsRepository", "azureDevopsBranch", "azureDevopsBuildPath",
			"customGitUrl", "customGitBranch", "customGitBuildPath", "customGitSSHKeyId",
			"dockerImage", "username", "password", "registryUrl",
		),
		sameReason("set through application.saveBuildType (dialect A), which the Dokploy UI uses",
			"buildType", "dockerfile", "dockerContextPath", "dockerBuildStage", "publishDirectory",
			"herokuVersion", "railpackVersion", "isStaticSpa",
		),
		sameReason("set through application.saveEnvironment (dialect A), which the Dokploy UI uses",
			"env", "buildArgs", "buildSecrets", "createEnvFile",
		),
	),
	// better-auth's refill quota fields: not exposed in the Dokploy UI, and
	// the resource models the rate limit through rateLimitMax and the window.
	"user.createApiKey": {
		"remaining":      "better-auth refill quota; not exposed in the Dokploy UI and not modelled",
		"refillAmount":   "better-auth refill quota; not exposed in the Dokploy UI and not modelled",
		"refillInterval": "better-auth refill quota; not exposed in the Dokploy UI and not modelled",
	},
}

// shmSizeReason covers the v0.31.5 shmSize column on application.update and
// the five engine .update endpoints. They are dialect B, so an absent key
// keeps the stored value.
const shmSizeReason = "v0.31.5 /dev/shm size; not modelled yet, and dialect B keeps the stored value when the key is absent"

// databaseUpdateExemptions is the shared list for the five engine .update
// endpoints (#51): the server-managed columns, the RequiresReplace
// credentials named per engine, the two columns the resource writes through
// the engine's own save* endpoints.
func databaseUpdateExemptions(engine string, replaceCredentials ...string) map[string]string {
	out := map[string]string{
		"appName":           "server-generated (suffixed for uniqueness on every create); Computed-only on the resource, never updated",
		"applicationStatus": "server-mutable status; a deploy moves it, Terraform must not write it",
		"createdAt":         "server-generated; not user configuration",
		"env":               "set through " + engine + ".saveEnvironment, which is the endpoint the Dokploy UI uses",
		"externalPort":      "set through " + engine + ".saveExternalPort, which is the endpoint the Dokploy UI uses",
		"shmSize":           shmSizeReason,
	}
	for _, c := range replaceCredentials {
		out[c] = "RequiresReplace on the resource: an in-place change would not migrate the running database"
	}
	return out
}

// sameReason builds an exemption map with one reason for every field.
func sameReason(reason string, fields ...string) map[string]string {
	out := make(map[string]string, len(fields))
	for _, f := range fields {
		out[f] = reason
	}
	return out
}

// mergeExemptions joins exemption maps; a field listed twice is a mistake.
func mergeExemptions(maps ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, m := range maps {
		for k, v := range m {
			if _, dup := out[k]; dup {
				panic("censusExempt: field " + k + " listed twice")
			}
			out[k] = v
		}
	}
	return out
}

type endpointFields struct {
	Fields   []string `json:"fields"`
	Required []string `json:"required"`
}

func loadEndpointFields(t *testing.T) map[string]endpointFields {
	t.Helper()
	raw, err := os.ReadFile("testdata/endpoint-fields.json")
	if err != nil {
		t.Fatalf("read endpoint-fields snapshot: %v", err)
	}
	var snapshot map[string]endpointFields
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatalf("decode endpoint-fields snapshot: %v", err)
	}
	return snapshot
}

func TestEndpointFieldCensus(t *testing.T) {
	snapshot := loadEndpointFields(t)

	for endpoint, reqStruct := range endpointStructs {
		entry, ok := snapshot[endpoint]
		if !ok {
			t.Errorf("%s: absent from testdata/endpoint-fields.json — regenerate the snapshot", endpoint)
			continue
		}
		typ := reflect.TypeOf(reqStruct)
		have := make(map[string]bool, typ.NumField())
		for _, f := range jsonFields(typ) {
			if name := jsonName(f); name != "" {
				have[name] = true
			}
		}
		for _, field := range entry.Fields {
			if have[field] || censusExempt[endpoint][field] != "" {
				continue
			}
			t.Errorf(
				"%s: the server accepts %q but %s has no such field and no censusExempt entry.\n"+
					"On a dialect A endpoint every key is sent on every call, so an unmodelled "+
					"field is reset to its schema default on every apply, silently, with an HTTP 200. "+
					"On a dialect B endpoint it is unmanageable from Terraform and nothing else reports it. "+
					"Either model it as a schema attribute or record why not in censusExempt.",
				endpoint, field, typ.Name())
		}
	}
}

// TestCensusExemptionsAreLive keeps the exemption list honest: an entry for a
// field the struct has since grown, or for an endpoint/field the server no
// longer accepts, is stale and must go. Without this, exemptions accumulate
// into a second, invisible blind list.
func TestCensusExemptionsAreLive(t *testing.T) {
	snapshot := loadEndpointFields(t)

	for endpoint, fields := range censusExempt {
		entry, ok := snapshot[endpoint]
		if !ok {
			t.Errorf("censusExempt[%q]: endpoint is not in the snapshot", endpoint)
			continue
		}
		accepted := make(map[string]bool, len(entry.Fields))
		for _, f := range entry.Fields {
			accepted[f] = true
		}
		reqStruct, ok := endpointStructs[endpoint]
		if !ok {
			t.Errorf("censusExempt[%q]: endpoint has no entry in endpointStructs", endpoint)
			continue
		}
		typ := reflect.TypeOf(reqStruct)
		for field, reason := range fields {
			if reason == "" {
				t.Errorf("censusExempt[%q][%q]: exemptions must carry a reason", endpoint, field)
			}
			if !accepted[field] {
				t.Errorf("censusExempt[%q][%q]: the server no longer accepts this field — drop the exemption", endpoint, field)
			}
			if _, has := fieldByJSONName(typ, field); has {
				t.Errorf("censusExempt[%q][%q]: %s now carries this field — drop the exemption", endpoint, field, typ.Name())
			}
		}
	}
}
