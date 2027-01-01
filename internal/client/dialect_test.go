package client

import (
	"reflect"
	"strings"
	"testing"
)

// mustAlwaysSend lists, per request struct, the JSON field names that have to
// reach the server on every call.
//
// See doc.go for why. In short: for dialect A an absent key is an HTTP 400,
// for dialect B an absent key silently keeps the stored value, and for
// dialect C an absent key ALSO silently keeps the stored value (only ""
// clears). None of the three ever means "clear this" for an absent key. So
// `omitempty` on any field listed here makes the corresponding Terraform
// attribute impossible to set back to null, which surfaces as a plan that
// shows the same diff forever.
//
// When you add a request struct for a dialect A, B, or C endpoint, add it
// here.
var mustAlwaysSend = []struct {
	value  any
	fields []string
}{
	{UpdateProjectRequest{}, []string{"description", "icon", "env"}},
	{CreateProjectRequest{}, []string{"env"}},
	{UpdateBuildsConcurrencyRequest{}, []string{"buildsConcurrency"}},
	{DeployComposeRequest{}, []string{"freshVolumes"}},
	// tag.update is dialect B; tag.bulkAssign replaces the set, so an
	// empty list must travel as [] (#63).
	{UpdateTagRequest{}, []string{"name", "color"}},
	{CreateTagRequest{}, []string{"color"}},
	{BulkAssignTagsRequest{}, []string{"tagIds"}},
	// project.reassign (v0.31.9) requires every key.
	{ReassignRequest{}, []string{"userId", "projectIds", "environmentIds", "services"}},
	// The five engines: the v1.3.0 operational settings (#51) are dialect B
	// pointers that clear with an explicit null; replicas (and mongo's
	// replicaSets) are bare values sent on every call.
	{UpdatePostgresRequest{}, []string{"description", "networkIds", "detachDokployNetwork", "command", "args", "cpuLimit", "cpuReservation", "memoryLimit", "memoryReservation", "replicas"}},
	{UpdateMysqlRequest{}, []string{"description", "databaseRootPassword", "networkIds", "detachDokployNetwork", "command", "args", "cpuLimit", "cpuReservation", "memoryLimit", "memoryReservation", "replicas"}},
	{UpdateMariadbRequest{}, []string{"description", "databaseRootPassword", "networkIds", "detachDokployNetwork", "command", "args", "cpuLimit", "cpuReservation", "memoryLimit", "memoryReservation", "replicas"}},
	{UpdateRedisRequest{}, []string{"description", "networkIds", "detachDokployNetwork", "command", "args", "cpuLimit", "cpuReservation", "memoryLimit", "memoryReservation", "replicas"}},
	{UpdateMongoRequest{}, []string{"description", "networkIds", "detachDokployNetwork", "replicaSets", "command", "args", "cpuLimit", "cpuReservation", "memoryLimit", "memoryReservation", "replicas"}},
	{UpdateApplicationRequest{}, []string{
		"description", "networkIds", "detachDokployNetwork",
		"title", "subtitle", "icon",
		"isPreviewDeploymentsActive", "previewEnv", "previewBuildArgs", "previewBuildSecrets",
		"previewCertificateType", "previewCustomCertResolver", "previewHttps", "previewLabels",
		"previewLimit", "previewPath", "previewPort", "previewRequireCollaboratorPermissions", "previewWildcard",
		"rollbackActive", "rollbackRegistryId",
		"buildServerId", "buildRegistryId", "cleanCache", "dropBuildPath",
	}},
	{UpdateDomainRequest{}, []string{
		"host", "path", "internalPath", "port", "https", "stripPath",
		"certificateType", "customCertResolver", "customEntrypoint",
		"serviceName", "forwardAuthEnabled", "domainType",
		"applicationId", "composeId", "enabled",
	}},
	{UpdateEnvironmentRequest{}, []string{"name", "description", "env"}},
	{CreateEnvironmentRequest{}, []string{"description"}},
	// Phase 2 records. sshKey.update is dialect B (null clears description);
	// server.update is dialect A; the certificate and ai updates carry the
	// full body because a partial one keeps (certificates) or fails (ai).
	{UpdateSSHKeyRequest{}, []string{"description"}},
	{CreateServerRequest{}, []string{"description", "sshKeyId", "enableDockerCleanup"}},
	{UpdateServerRequest{}, []string{"description", "sshKeyId", "enableDockerCleanup", "command"}},
	{CreateCertificateRequest{}, []string{"serverId", "autoRenew"}},
	{UpdateCertificateRequest{}, []string{"name", "certificateData", "privateKey"}},
	{UpdateAIRequest{}, []string{"name", "apiUrl", "apiKey", "model", "isEnabled"}},
	// registry.update: a nil password stays off the body so the server keeps
	// the stored one, because no read path returns it since v0.31.6.
	{UpdateRegistryRequest{}, []string{"registryName", "username", "registryUrl", "registryType", "imagePrefix"}},
	{UpdateGitlabRequest{}, []string{"name", "gitlabUrl", "applicationId", "secret", "groupName", "redirectUri", "gitlabInternalUrl"}},
	{UpdateBitbucketRequest{}, []string{"name", "bitbucketUsername", "appPassword", "apiToken", "bitbucketWorkspaceName"}},
	{UpdateGiteaRequest{}, []string{"name", "giteaUrl", "clientId", "clientSecret", "redirectUri", "scopes", "giteaInternalUrl"}},
	// "" keeps the stored token; the struct always sends the key.
	{UpdateAzureDevopsRequest{}, []string{"name", "organizationUrl", "personalAccessToken"}},
	// The notification updates keep an absent key and reject a null string,
	// so the resource sends the full body; "" clears an optional string.
	// projectIds clears with null and rejects [] (v0.32.0).
	{NotificationBase{}, []string{"name", "projectIds"}},
	{UpdateSlackNotificationRequest{}, []string{"name", "appDeploy", "serverThreshold", "webhookUrl", "channel"}},
	{UpdateTelegramNotificationRequest{}, []string{"botToken", "chatId", "messageThreadId"}},
	{UpdateMattermostNotificationRequest{}, []string{"webhookUrl", "channel", "username"}},
	{UpdateNtfyNotificationRequest{}, []string{"serverUrl", "topic", "accessToken", "priority"}},
	{UpdatePushoverNotificationRequest{}, []string{"userKey", "apiToken", "priority", "retry", "expire"}},
	{UpdateCustomNotificationRequest{}, []string{"endpoint", "headers"}},
	{UpdateOrganizationRequest{}, []string{"name", "logo"}},
	{UpdateSignInRequirementRequest{}, []string{"requirement"}},
	{AssignPermissionsRequest{}, []string{"accessedProjects", "accessedEnvironments", "accessedServices", "accessedServers", "accessedGitProviders",
		"canAccessToAPI", "canAccessToDocker", "canAccessToGitProviders", "canAccessToSSHKeys", "canAccessToTraefikFiles",
		"canCreateEnvironments", "canCreateProjects", "canCreateServices", "canDeleteEnvironments", "canDeleteProjects", "canDeleteServices"}},
	// The dialect A application endpoints. Until wave 3 none of them was in
	// this table at all: it held only dialect B Update* structs, so the
	// endpoints where an absent key is a hard 400 were entirely unguarded.
	{SaveGithubProviderRequest{}, []string{"triggerType", "triggerTags", "watchPaths", "enableSubmodules"}},
	{SaveGitlabProviderRequest{}, []string{"watchPaths", "enableSubmodules"}},
	{SaveBitbucketProviderRequest{}, []string{"watchPaths", "enableSubmodules"}},
	{SaveGiteaProviderRequest{}, []string{"watchPaths", "enableSubmodules"}},
	{SaveAzureDevopsProviderRequest{}, []string{"azureDevopsBuildPath", "enableSubmodules"}},
	{SaveGitProviderRequest{}, []string{"customGitSSHKeyId", "watchPaths", "enableSubmodules"}},
	{SaveDockerProviderRequest{}, []string{"username", "password", "registryUrl"}},
	{SaveBuildTypeRequest{}, []string{
		"dockerfile", "dockerContextPath", "dockerBuildStage",
		"publishDirectory", "herokuVersion", "railpackVersion", "isStaticSpa",
	}},
	{SaveApplicationEnvironmentRequest{}, []string{"env", "buildArgs", "buildSecrets", "createEnvFile"}},
	{CreateMountRequest{}, []string{"hostPath", "volumeName", "filePath", "content"}},
	{UpdateMountRequest{}, []string{"hostPath", "volumeName", "filePath", "content"}},
	{CreateScheduleRequest{}, []string{"description", "script", "enabled", "timezone", "serviceName"}},
	{UpdateScheduleRequest{}, []string{"description", "script", "enabled", "timezone", "serviceName"}},
	{CreateVolumeBackupRequest{}, []string{"serviceName", "keepLatestCount", "enabled"}},
	{UpdateVolumeBackupRequest{}, []string{"serviceName", "keepLatestCount", "enabled"}},
	{CreateBackupRequest{}, []string{"serviceName", "keepLatestCount", "enabled", "metadata", "customName"}},
	{UpdateBackupRequest{}, []string{"serviceName", "keepLatestCount", "enabled", "metadata", "customName"}},
	{CreateWebServerBackupRequest{}, []string{"keepLatestCount", "enabled", "customName"}},
	// telemetryProvider.update is dialect B, and no read returns endpoint,
	// apiKey or apiSecret, so each update sends every field; null clears.
	{CreateTelemetryProviderRequest{}, []string{"endpoint", "apiKey", "apiSecret", "extraConfig", "enabled"}},
	{UpdateTelemetryProviderRequest{}, []string{"endpoint", "apiKey", "apiSecret", "extraConfig", "enabled"}},
	// The web server settings: host clears with "", letsEncryptEmail and
	// cronExpression clear with null, and https is dialect B.
	{AssignWebServerDomainRequest{}, []string{"host", "certificateType", "letsEncryptEmail", "https"}},
	{UpdateWebServerIPRequest{}, []string{"serverIp"}},
	{UpdateLogCleanupRequest{}, []string{"cronExpression"}},
	{UpdateWebServerDockerCleanupRequest{}, []string{"enableDockerCleanup"}},
	{UpdateWebServerBuildsConcurrencyRequest{}, []string{"buildsConcurrency"}},
	// An absent enabled is a 400; false is the value that revokes.
	{UpdateS3EnvAuthRequest{}, []string{"enabled"}},
	{UpdateMCPSettingsRequest{}, []string{"enabled"}},
	// An absent capability stores false; resources needs all three lists.
	{APIKeyCapabilities{}, []string{
		"canCreateProjects", "canDeleteProjects", "canCreateEnvironments", "canDeleteEnvironments",
		"canCreateServices", "canDeleteServices", "canAccessToDocker", "canAccessToTraefikFiles",
		"canAccessToSSHKeys", "canAccessToGitProviders",
	}},
	{APIKeyAccess{}, []string{"resources"}},
	{APIKeyResources{}, []string{"accessedProjects", "accessedEnvironments", "accessedServices"}},
	// An absent sharedWithOrganization stores false.
	{ToggleGitProviderShareRequest{}, []string{"sharedWithOrganization"}},
	// patch.update is dialect B; content clears with "".
	{CreatePatchRequest{}, []string{"applicationId", "composeId", "content", "type"}},
	{UpdatePatchRequest{}, []string{"filePath", "content", "type", "enabled"}},
	// branch and tag reject null, and exactly one of them applies.
	{CreatePreviewDeploymentRequest{}, []string{"applicationId"}},
	// compose.update is dialect B at the endpoint level, but its fields
	// split three ways (doc.go). Every managed field is listed: the dialect
	// C group and the two enums because they must reach the wire as "" to
	// clear, the rest because a nil must marshal to an explicit null.
	{UpdateComposeRequest{}, []string{
		"name", "composePath", "command", "suffix", "composeFile",
		"composeType", "sourceType",
		"description", "repository", "owner", "branch", "githubId",
		"customGitUrl", "customGitBranch", "customGitSSHKeyId",
		"triggerType", "triggerTags", "autoDeploy", "enableSubmodules", "randomize", "pullImages",
		"watchPaths", "icon", "serviceNetworks",
	}},
	{SaveComposeEnvironmentRequest{}, []string{"env", "createEnvFile"}},
	// libsql.update is dialect B: an absent key keeps the stored value.
	// This row lists every clearable pointer field on UpdateLibsqlRequest -
	// description, sqldPrimaryUrl, command, cpuLimit, cpuReservation,
	// memoryLimit, memoryReservation - plus the v0.30.0 network pair,
	// networkIds and detachDokployNetwork. Each one needs an explicit
	// null on the wire to clear the stored value, so omitempty on any of
	// them would drop that null and freeze the field at whatever the
	// server already holds.
	//
	// The struct's other fields - name, databaseUser, databasePassword,
	// sqldNode, enableNamespaces, dockerImage, replicas - keep their
	// omitempty tag on purpose: they are plain strings or values with an
	// update-if-present shape, not nullable-clear fields, so this row
	// does not guard them. See libsql.go's UpdateLibsqlRequest doc
	// comment for the field-by-field reasoning.
	// The eleven swarm columns (#69) are embedded in every service update
	// request. A nil column must marshal to an explicit null: an absent key
	// would keep the stored value (dialect B).
	{Swarm{}, []string{
		"healthCheckSwarm", "restartPolicySwarm", "placementSwarm", "updateConfigSwarm",
		"rollbackConfigSwarm", "modeSwarm", "labelsSwarm", "networkSwarm",
		"endpointSpecSwarm", "ulimitsSwarm", "stopGracePeriodSwarm",
	}},
	{UpdateLibsqlRequest{}, []string{
		"description", "sqldPrimaryUrl", "command", "cpuLimit",
		"cpuReservation", "memoryLimit", "memoryReservation",
		"networkIds", "detachDokployNetwork",
	}},
}

// inMustAlwaysSend reports whether a request struct is registered above. It
// is what stops a new dialect A endpoint from reaching the server with no
// omitempty guard at all — the exact gap the five entries above just closed.
func inMustAlwaysSend(typ reflect.Type) bool {
	for _, tc := range mustAlwaysSend {
		if reflect.TypeOf(tc.value) == typ {
			return true
		}
	}
	return false
}

func TestRequestStructsNeverOmitMustSendFields(t *testing.T) {
	for _, tc := range mustAlwaysSend {
		typ := reflect.TypeOf(tc.value)
		for _, want := range tc.fields {
			field, ok := fieldByJSONName(typ, want)
			if !ok {
				t.Errorf("%s: no field carries json name %q", typ.Name(), want)
				continue
			}
			if hasOmitempty(field) {
				t.Errorf(
					"%s.%s has `omitempty` on json:%q.\n"+
						"See internal/client/doc.go: for this endpoint an absent key is "+
						"either an HTTP 400 or a silent keep-the-old-value, never a clear. "+
						"With omitempty a null Terraform value vanishes from the request "+
						"body, so the attribute can never be cleared and every subsequent "+
						"plan shows the same diff.",
					typ.Name(), field.Name, want)
			}
		}
	}
}

// jsonFields lists the fields a struct marshals, descending into an
// embedded struct the way encoding/json flattens it (NotificationBase in
// the notification requests). An embedded struct with its own json tag is
// a nested object, not a flattening, and is returned as one field.
func jsonFields(t reflect.Type) []reflect.StructField {
	var out []reflect.StructField
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Anonymous && f.Type.Kind() == reflect.Struct && f.Tag.Get("json") == "" {
			out = append(out, jsonFields(f.Type)...)
			continue
		}
		out = append(out, f)
	}
	return out
}

func fieldByJSONName(t reflect.Type, name string) (reflect.StructField, bool) {
	for _, f := range jsonFields(t) {
		if jsonName(f) == name {
			return f, true
		}
	}
	return reflect.StructField{}, false
}

// jsonName is the wire name a field marshals to: the json tag's first
// comma-separated element. It is "" for an untagged field and for `json:"-"`,
// both of which mean the field never reaches the server.
func jsonName(f reflect.StructField) string {
	name := strings.Split(f.Tag.Get("json"), ",")[0]
	if name == "-" {
		return ""
	}
	return name
}

func hasOmitempty(f reflect.StructField) bool {
	parts := strings.Split(f.Tag.Get("json"), ",")
	for _, p := range parts[1:] {
		if p == "omitempty" {
			return true
		}
	}
	return false
}
