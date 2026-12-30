package application

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
	"github.com/vanillauys/terraform-provider-dokploy/internal/swarm"
	"github.com/vanillauys/terraform-provider-dokploy/internal/tfutil"
)

var objectAsOptions = basetypes.ObjectAsOptions{UnhandledNullAsEmpty: true, UnhandledUnknownAsEmpty: true}

type resourceModel struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	Description       types.String `tfsdk:"description"`
	EnvironmentID     types.String `tfsdk:"environment_id"`
	AppName           types.String `tfsdk:"app_name"`
	AppNamePrefix     types.String `tfsdk:"app_name_prefix"`
	ServerID          types.String `tfsdk:"server_id"`
	Github            types.Object `tfsdk:"github"`
	Git               types.Object `tfsdk:"git"`
	Docker            types.Object `tfsdk:"docker"`
	Gitlab            types.Object `tfsdk:"gitlab"`
	Bitbucket         types.Object `tfsdk:"bitbucket"`
	Gitea             types.Object `tfsdk:"gitea"`
	AzureDevops       types.Object `tfsdk:"azure_devops"`
	Build             types.Object `tfsdk:"build"`
	Env               types.String `tfsdk:"env"`
	BuildArgs         types.String `tfsdk:"build_args"`
	BuildSecrets      types.String `tfsdk:"build_secrets"`
	CreateEnvFile     types.Bool   `tfsdk:"create_env_file"`
	WatchPaths        types.List   `tfsdk:"watch_paths"`
	EnableSubmodules  types.Bool   `tfsdk:"enable_submodules"`
	AutoDeploy        types.Bool   `tfsdk:"auto_deploy"`
	Replicas          types.Int64  `tfsdk:"replicas"`
	CPULimit          types.String `tfsdk:"cpu_limit"`
	MemoryLimit       types.String `tfsdk:"memory_limit"`
	CPUReservation    types.String `tfsdk:"cpu_reservation"`
	MemoryReservation types.String `tfsdk:"memory_reservation"`
	Command           types.String `tfsdk:"command"`
	Args              types.List   `tfsdk:"args"`
	RegistryID        types.String `tfsdk:"registry_id"`
	Status            types.String `tfsdk:"status"`
	CreatedAt         types.String `tfsdk:"created_at"`
	RefreshToken      types.String `tfsdk:"refresh_token"`
	AssignedTo        types.String `tfsdk:"assigned_to"`
	DeployOnChange    types.Bool   `tfsdk:"deploy_on_change"`
	DeploymentTimeout types.String `tfsdk:"deployment_timeout"`

	NetworkIDs           types.Set  `tfsdk:"network_ids"`
	DetachDokployNetwork types.Bool `tfsdk:"detach_dokploy_network"`

	// v1.4.0 (#52): display fields, the two blocks (settings.go), and the
	// build settings that application.update carries.
	Title              types.String `tfsdk:"title"`
	Subtitle           types.String `tfsdk:"subtitle"`
	Icon               types.String `tfsdk:"icon"`
	PreviewDeployments types.Object `tfsdk:"preview_deployments"`
	Rollback           types.Object `tfsdk:"rollback"`
	BuildServerID      types.String `tfsdk:"build_server_id"`
	BuildRegistryID    types.String `tfsdk:"build_registry_id"`
	CleanCache         types.Bool   `tfsdk:"clean_cache"`
	DropBuildPath      types.String `tfsdk:"drop_build_path"`

	// v1.8.0 (#69): the Swarm service specification (internal/swarm).
	Swarm types.Object `tfsdk:"swarm"`
}

type githubModel struct {
	Owner       types.String `tfsdk:"owner"`
	Repository  types.String `tfsdk:"repository"`
	Branch      types.String `tfsdk:"branch"`
	BuildPath   types.String `tfsdk:"build_path"`
	GithubID    types.String `tfsdk:"github_id"`
	TriggerType types.String `tfsdk:"trigger_type"`
	TriggerTags types.List   `tfsdk:"trigger_tags"`
}

type gitModel struct {
	URL       types.String `tfsdk:"url"`
	Branch    types.String `tfsdk:"branch"`
	BuildPath types.String `tfsdk:"build_path"`
	SSHKeyID  types.String `tfsdk:"ssh_key_id"`
}

type dockerModel struct {
	Image       types.String `tfsdk:"image"`
	Username    types.String `tfsdk:"username"`
	Password    types.String `tfsdk:"password"`
	RegistryURL types.String `tfsdk:"registry_url"`
}

type buildModel struct {
	Type             types.String `tfsdk:"type"`
	Dockerfile       types.String `tfsdk:"dockerfile"`
	ContextPath      types.String `tfsdk:"context_path"`
	BuildStage       types.String `tfsdk:"build_stage"`
	PublishDirectory types.String `tfsdk:"publish_directory"`
	IsStaticSpa      types.Bool   `tfsdk:"is_static_spa"`
	HerokuVersion    types.String `tfsdk:"heroku_version"`
	RailpackVersion  types.String `tfsdk:"railpack_version"`
}

var githubAttrTypes = map[string]attr.Type{
	"owner": types.StringType, "repository": types.StringType, "branch": types.StringType,
	"build_path": types.StringType, "github_id": types.StringType,
	"trigger_type": types.StringType, "trigger_tags": types.ListType{ElemType: types.StringType},
}

var gitAttrTypes = map[string]attr.Type{
	"url": types.StringType, "branch": types.StringType, "build_path": types.StringType,
	"ssh_key_id": types.StringType,
}

var dockerAttrTypes = map[string]attr.Type{
	"image": types.StringType, "username": types.StringType, "password": types.StringType,
	"registry_url": types.StringType,
}

// The gitlab, bitbucket and gitea sources (phase 2). Each mirrors the
// github block: a provider id, the repository coordinates, and a build
// path. GitLab also needs the numeric project id and the path namespace
// ("group/project") that the GitLab API addresses a project by.
type gitlabModel struct {
	GitlabID      types.String `tfsdk:"gitlab_id"`
	Owner         types.String `tfsdk:"owner"`
	Repository    types.String `tfsdk:"repository"`
	Branch        types.String `tfsdk:"branch"`
	BuildPath     types.String `tfsdk:"build_path"`
	ProjectID     types.Int64  `tfsdk:"project_id"`
	PathNamespace types.String `tfsdk:"path_namespace"`
}

type bitbucketModel struct {
	BitbucketID    types.String `tfsdk:"bitbucket_id"`
	Owner          types.String `tfsdk:"owner"`
	Repository     types.String `tfsdk:"repository"`
	RepositorySlug types.String `tfsdk:"repository_slug"`
	Branch         types.String `tfsdk:"branch"`
	BuildPath      types.String `tfsdk:"build_path"`
}

type giteaModel struct {
	GiteaID    types.String `tfsdk:"gitea_id"`
	Owner      types.String `tfsdk:"owner"`
	Repository types.String `tfsdk:"repository"`
	Branch     types.String `tfsdk:"branch"`
	BuildPath  types.String `tfsdk:"build_path"`
}

var gitlabAttrTypes = map[string]attr.Type{
	"gitlab_id": types.StringType, "owner": types.StringType, "repository": types.StringType,
	"branch": types.StringType, "build_path": types.StringType, "project_id": types.Int64Type,
	"path_namespace": types.StringType,
}

var bitbucketAttrTypes = map[string]attr.Type{
	"bitbucket_id": types.StringType, "owner": types.StringType, "repository": types.StringType,
	"repository_slug": types.StringType, "branch": types.StringType, "build_path": types.StringType,
}

var giteaAttrTypes = map[string]attr.Type{
	"gitea_id": types.StringType, "owner": types.StringType, "repository": types.StringType,
	"branch": types.StringType, "build_path": types.StringType,
}

// The azure-devops source (v0.31.13) addresses a repository by project.
type azureDevopsModel struct {
	AzureDevopsID types.String `tfsdk:"azure_devops_id"`
	Project       types.String `tfsdk:"project"`
	Repository    types.String `tfsdk:"repository"`
	Branch        types.String `tfsdk:"branch"`
	BuildPath     types.String `tfsdk:"build_path"`
}

var azureDevopsAttrTypes = map[string]attr.Type{
	"azure_devops_id": types.StringType, "project": types.StringType, "repository": types.StringType,
	"branch": types.StringType, "build_path": types.StringType,
}

var buildAttrTypes = map[string]attr.Type{
	"type": types.StringType, "dockerfile": types.StringType, "context_path": types.StringType,
	"build_stage": types.StringType, "publish_directory": types.StringType,
	"is_static_spa": types.BoolType, "heroku_version": types.StringType,
	"railpack_version": types.StringType,
}

// deployNeeded: sources, build settings, env and build args trigger deploys.
// network_ids / detach_dokploy_network are here too: the v0.30.0 release
// notes say a network attachment change only takes effect on the next
// deploy. The settings of the running service (replicas, command, args, the
// limits, the registries, the build server) follow the same rule:
// application.update stores them, and only a deploy applies them.
func deployNeeded(plan, state resourceModel) bool {
	return !plan.Github.Equal(state.Github) ||
		!plan.Git.Equal(state.Git) ||
		!plan.Docker.Equal(state.Docker) ||
		!plan.Gitlab.Equal(state.Gitlab) ||
		!plan.Bitbucket.Equal(state.Bitbucket) ||
		!plan.Gitea.Equal(state.Gitea) ||
		!plan.AzureDevops.Equal(state.AzureDevops) ||
		!plan.Build.Equal(state.Build) ||
		!plan.Env.Equal(state.Env) ||
		!plan.BuildArgs.Equal(state.BuildArgs) ||
		!plan.BuildSecrets.Equal(state.BuildSecrets) ||
		!plan.CreateEnvFile.Equal(state.CreateEnvFile) ||
		!plan.WatchPaths.Equal(state.WatchPaths) ||
		!plan.EnableSubmodules.Equal(state.EnableSubmodules) ||
		!plan.NetworkIDs.Equal(state.NetworkIDs) ||
		!plan.DetachDokployNetwork.Equal(state.DetachDokployNetwork) ||
		!plan.Replicas.Equal(state.Replicas) ||
		!plan.CPULimit.Equal(state.CPULimit) ||
		!plan.MemoryLimit.Equal(state.MemoryLimit) ||
		!plan.CPUReservation.Equal(state.CPUReservation) ||
		!plan.MemoryReservation.Equal(state.MemoryReservation) ||
		!plan.Command.Equal(state.Command) ||
		!plan.Args.Equal(state.Args) ||
		!plan.RegistryID.Equal(state.RegistryID) ||
		!plan.BuildServerID.Equal(state.BuildServerID) ||
		!plan.BuildRegistryID.Equal(state.BuildRegistryID) ||
		!plan.Swarm.Equal(state.Swarm)
}

// unchangedExceptStatus reports whether plan and state agree on every
// attribute other than `status`. When they do, the apply is a no-op and
// ModifyPlan may safely carry the prior status forward (see ModifyPlan's
// doc comment for why doing so unconditionally would be a bug).
//
// Every field of resourceModel except Status must be listed here.
// TestUnchangedExceptStatusCoversEveryField fails if a field is added to
// the model and forgotten here.
func unchangedExceptStatus(plan, state resourceModel) bool {
	return plan.ID.Equal(state.ID) &&
		plan.Name.Equal(state.Name) &&
		plan.Description.Equal(state.Description) &&
		plan.EnvironmentID.Equal(state.EnvironmentID) &&
		plan.AppName.Equal(state.AppName) &&
		plan.AppNamePrefix.Equal(state.AppNamePrefix) &&
		plan.ServerID.Equal(state.ServerID) &&
		plan.Github.Equal(state.Github) &&
		plan.Git.Equal(state.Git) &&
		plan.Docker.Equal(state.Docker) &&
		plan.Gitlab.Equal(state.Gitlab) &&
		plan.Bitbucket.Equal(state.Bitbucket) &&
		plan.Gitea.Equal(state.Gitea) &&
		plan.AzureDevops.Equal(state.AzureDevops) &&
		plan.Build.Equal(state.Build) &&
		plan.Env.Equal(state.Env) &&
		plan.BuildArgs.Equal(state.BuildArgs) &&
		plan.BuildSecrets.Equal(state.BuildSecrets) &&
		plan.CreateEnvFile.Equal(state.CreateEnvFile) &&
		plan.WatchPaths.Equal(state.WatchPaths) &&
		plan.EnableSubmodules.Equal(state.EnableSubmodules) &&
		plan.AutoDeploy.Equal(state.AutoDeploy) &&
		plan.Replicas.Equal(state.Replicas) &&
		plan.CPULimit.Equal(state.CPULimit) &&
		plan.MemoryLimit.Equal(state.MemoryLimit) &&
		plan.CPUReservation.Equal(state.CPUReservation) &&
		plan.MemoryReservation.Equal(state.MemoryReservation) &&
		plan.Command.Equal(state.Command) &&
		plan.Args.Equal(state.Args) &&
		plan.RegistryID.Equal(state.RegistryID) &&
		plan.CreatedAt.Equal(state.CreatedAt) &&
		plan.RefreshToken.Equal(state.RefreshToken) &&
		plan.AssignedTo.Equal(state.AssignedTo) &&
		plan.DeployOnChange.Equal(state.DeployOnChange) &&
		plan.DeploymentTimeout.Equal(state.DeploymentTimeout) &&
		plan.NetworkIDs.Equal(state.NetworkIDs) &&
		plan.DetachDokployNetwork.Equal(state.DetachDokployNetwork) &&
		plan.Title.Equal(state.Title) &&
		plan.Subtitle.Equal(state.Subtitle) &&
		plan.Icon.Equal(state.Icon) &&
		plan.PreviewDeployments.Equal(state.PreviewDeployments) &&
		plan.Rollback.Equal(state.Rollback) &&
		plan.BuildServerID.Equal(state.BuildServerID) &&
		plan.BuildRegistryID.Equal(state.BuildRegistryID) &&
		plan.CleanCache.Equal(state.CleanCache) &&
		plan.DropBuildPath.Equal(state.DropBuildPath) &&
		plan.Swarm.Equal(state.Swarm)
}

// strOrNull treats null and "" alike as unset. See tfutil.StringOrNull for
// why the empty string has to collapse: Dokploy stores "" for a field cleared
// through its UI, and a Read that reported "" would diff against config's null
// forever.
func strOrNull(s *string) types.String { return tfutil.StringOrNull(s) }

// watchPathsValue maps the server's watchPaths onto the `watch_paths`
// attribute. Dokploy reads it back as JSON null when unset, which decodes to
// a nil slice, and that must become a null list rather than an empty one:
// `watch_paths` is Optional with no Default, so removing it from config
// reverts to null, and flattening nil as [] would make Read disagree with
// the plan forever.
func watchPathsValue(ctx context.Context, paths []string, diags *diag.Diagnostics) types.List {
	return stringListValue(ctx, paths, diags)
}

// stringListValue maps a server string array onto a list attribute. A nil
// slice (JSON null) becomes a NULL list, not an empty one: these attributes
// are Optional with no Default, so removing one from config reverts to null,
// and flattening nil as [] would make Read disagree with the plan forever.
func stringListValue(ctx context.Context, items []string, diags *diag.Diagnostics) types.List {
	if items == nil {
		return types.ListNull(types.StringType)
	}
	list, d := types.ListValueFrom(ctx, types.StringType, items)
	diags.Append(d...)
	return list
}

// The four builders below turn the model into a dialect A request body.
//
// They are pure functions, and deliberately separate from the resource's
// save* methods, so TestSaveRequestsReadEveryFieldFromTheModel can reflect
// over their output. That test is the resource-layer half of the invariant
// in internal/client/blind_field_test.go: the client half proves each
// request is a struct with a full field set, this half proves every field of
// it is populated from an attribute rather than a literal.
//
// Fields inlined in a save* method are invisible to that test. Keep them
// here.

func githubRequest(ctx context.Context, id string, m resourceModel) (client.SaveGithubProviderRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	var gh githubModel
	diags.Append(m.Github.As(ctx, &gh, objectAsOptions)...)
	return client.SaveGithubProviderRequest{
		ApplicationID:    id,
		Owner:            gh.Owner.ValueString(),
		Repository:       gh.Repository.ValueString(),
		Branch:           gh.Branch.ValueString(),
		BuildPath:        gh.BuildPath.ValueString(),
		GithubID:         gh.GithubID.ValueString(),
		TriggerType:      gh.TriggerType.ValueString(),
		TriggerTags:      tfutil.StringListRequest(ctx, gh.TriggerTags, &diags),
		WatchPaths:       watchPathsRequest(ctx, m.WatchPaths, &diags),
		EnableSubmodules: m.EnableSubmodules.ValueBoolPointer(),
	}, diags
}

func gitRequest(ctx context.Context, id string, m resourceModel) (client.SaveGitProviderRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	var g gitModel
	diags.Append(m.Git.As(ctx, &g, objectAsOptions)...)
	return client.SaveGitProviderRequest{
		ApplicationID:      id,
		CustomGitURL:       g.URL.ValueString(),
		CustomGitBranch:    g.Branch.ValueString(),
		CustomGitBuildPath: g.BuildPath.ValueString(),
		CustomGitSSHKeyID:  g.SSHKeyID.ValueStringPointer(),
		WatchPaths:         watchPathsRequest(ctx, m.WatchPaths, &diags),
		EnableSubmodules:   m.EnableSubmodules.ValueBoolPointer(),
	}, diags
}

func dockerRequest(ctx context.Context, id string, m resourceModel) (client.SaveDockerProviderRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	var d dockerModel
	diags.Append(m.Docker.As(ctx, &d, objectAsOptions)...)
	return client.SaveDockerProviderRequest{
		ApplicationID: id,
		DockerImage:   d.Image.ValueString(),
		Username:      d.Username.ValueStringPointer(),
		Password:      d.Password.ValueStringPointer(),
		RegistryURL:   d.RegistryURL.ValueStringPointer(),
	}, diags
}

func gitlabRequest(ctx context.Context, id string, m resourceModel) (client.SaveGitlabProviderRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	var g gitlabModel
	diags.Append(m.Gitlab.As(ctx, &g, objectAsOptions)...)
	return client.SaveGitlabProviderRequest{
		ApplicationID:       id,
		GitlabID:            g.GitlabID.ValueString(),
		GitlabOwner:         g.Owner.ValueString(),
		GitlabRepository:    g.Repository.ValueString(),
		GitlabBranch:        g.Branch.ValueString(),
		GitlabBuildPath:     g.BuildPath.ValueString(),
		GitlabProjectID:     g.ProjectID.ValueInt64(),
		GitlabPathNamespace: g.PathNamespace.ValueString(),
		WatchPaths:          watchPathsRequest(ctx, m.WatchPaths, &diags),
		EnableSubmodules:    m.EnableSubmodules.ValueBoolPointer(),
	}, diags
}

func bitbucketRequest(ctx context.Context, id string, m resourceModel) (client.SaveBitbucketProviderRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	var b bitbucketModel
	diags.Append(m.Bitbucket.As(ctx, &b, objectAsOptions)...)
	return client.SaveBitbucketProviderRequest{
		ApplicationID:           id,
		BitbucketID:             b.BitbucketID.ValueString(),
		BitbucketOwner:          b.Owner.ValueString(),
		BitbucketRepository:     b.Repository.ValueString(),
		BitbucketRepositorySlug: b.RepositorySlug.ValueString(),
		BitbucketBranch:         b.Branch.ValueString(),
		BitbucketBuildPath:      b.BuildPath.ValueString(),
		WatchPaths:              watchPathsRequest(ctx, m.WatchPaths, &diags),
		EnableSubmodules:        m.EnableSubmodules.ValueBoolPointer(),
	}, diags
}

func giteaRequest(ctx context.Context, id string, m resourceModel) (client.SaveGiteaProviderRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	var g giteaModel
	diags.Append(m.Gitea.As(ctx, &g, objectAsOptions)...)
	return client.SaveGiteaProviderRequest{
		ApplicationID:    id,
		GiteaID:          g.GiteaID.ValueString(),
		GiteaOwner:       g.Owner.ValueString(),
		GiteaRepository:  g.Repository.ValueString(),
		GiteaBranch:      g.Branch.ValueString(),
		GiteaBuildPath:   g.BuildPath.ValueString(),
		WatchPaths:       watchPathsRequest(ctx, m.WatchPaths, &diags),
		EnableSubmodules: m.EnableSubmodules.ValueBoolPointer(),
	}, diags
}

func azureDevopsRequest(ctx context.Context, id string, m resourceModel) (client.SaveAzureDevopsProviderRequest, diag.Diagnostics) {
	var a azureDevopsModel
	diags := m.AzureDevops.As(ctx, &a, objectAsOptions)
	return client.SaveAzureDevopsProviderRequest{
		ApplicationID:         id,
		AzureDevopsID:         a.AzureDevopsID.ValueString(),
		AzureDevopsProject:    a.Project.ValueString(),
		AzureDevopsRepository: a.Repository.ValueString(),
		AzureDevopsBranch:     a.Branch.ValueString(),
		AzureDevopsBuildPath:  a.BuildPath.ValueString(),
		EnableSubmodules:      m.EnableSubmodules.ValueBoolPointer(),
	}, diags
}

func buildTypeRequest(ctx context.Context, id string, m resourceModel) (client.SaveBuildTypeRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	var b buildModel
	diags.Append(m.Build.As(ctx, &b, objectAsOptions)...)
	return client.SaveBuildTypeRequest{
		ApplicationID:     id,
		BuildType:         b.Type.ValueString(),
		Dockerfile:        b.Dockerfile.ValueStringPointer(),
		DockerContextPath: b.ContextPath.ValueStringPointer(),
		DockerBuildStage:  b.BuildStage.ValueStringPointer(),
		PublishDirectory:  b.PublishDirectory.ValueStringPointer(),
		HerokuVersion:     b.HerokuVersion.ValueStringPointer(),
		RailpackVersion:   b.RailpackVersion.ValueStringPointer(),
		IsStaticSpa:       b.IsStaticSpa.ValueBoolPointer(),
	}, diags
}

// operationalChanged reports whether any application.update-only attribute
// differs. Update calls the endpoint when this is true even if name and
// description are untouched — otherwise changing, say, replicas alone would
// write state and never reach the server.
//
// preview_deployments compares as a whole object, so a change of
// build_secrets_wo_version alone starts an update: the version is the one
// signal that a write-only secret changed.
func operationalChanged(plan, state resourceModel) bool {
	return !plan.AutoDeploy.Equal(state.AutoDeploy) ||
		!plan.Title.Equal(state.Title) ||
		!plan.Subtitle.Equal(state.Subtitle) ||
		!plan.Icon.Equal(state.Icon) ||
		!plan.PreviewDeployments.Equal(state.PreviewDeployments) ||
		!plan.Rollback.Equal(state.Rollback) ||
		!plan.BuildServerID.Equal(state.BuildServerID) ||
		!plan.BuildRegistryID.Equal(state.BuildRegistryID) ||
		!plan.CleanCache.Equal(state.CleanCache) ||
		!plan.DropBuildPath.Equal(state.DropBuildPath) ||
		!plan.Replicas.Equal(state.Replicas) ||
		!plan.CPULimit.Equal(state.CPULimit) ||
		!plan.MemoryLimit.Equal(state.MemoryLimit) ||
		!plan.CPUReservation.Equal(state.CPUReservation) ||
		!plan.MemoryReservation.Equal(state.MemoryReservation) ||
		!plan.Command.Equal(state.Command) ||
		!plan.Args.Equal(state.Args) ||
		!plan.RegistryID.Equal(state.RegistryID) ||
		!plan.NetworkIDs.Equal(state.NetworkIDs) ||
		!plan.DetachDokployNetwork.Equal(state.DetachDokployNetwork) ||
		!plan.Swarm.Equal(state.Swarm)
}

// updateRequest builds the application.update body. Dialect B: every key is
// sent explicitly so a nil pointer clears the field rather than silently
// preserving it. cfg is the config model, which alone carries the
// write-only preview build secret (see previewRequest).
func updateRequest(ctx context.Context, id string, m, cfg resourceModel) (client.UpdateApplicationRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	swarmColumns, swarmDiags := swarm.Expand(m.Swarm)
	diags.Append(swarmDiags...)
	return client.UpdateApplicationRequest{
		Swarm:                    swarmColumns,
		Title:                    m.Title.ValueStringPointer(),
		Subtitle:                 m.Subtitle.ValueStringPointer(),
		Icon:                     m.Icon.ValueStringPointer(),
		ApplicationPreviewUpdate: previewRequest(ctx, m.PreviewDeployments, cfg.PreviewDeployments, &diags),
		ApplicationRollback:      rollbackRequest(ctx, m.Rollback, &diags),
		ApplicationBuildSettings: buildSettingsRequest(m),

		ApplicationID:        id,
		Name:                 m.Name.ValueString(),
		Description:          m.Description.ValueStringPointer(),
		AutoDeploy:           m.AutoDeploy.ValueBoolPointer(),
		Replicas:             m.Replicas.ValueInt64(),
		CPULimit:             m.CPULimit.ValueStringPointer(),
		MemoryLimit:          m.MemoryLimit.ValueStringPointer(),
		CPUReservation:       m.CPUReservation.ValueStringPointer(),
		MemoryReservation:    m.MemoryReservation.ValueStringPointer(),
		Command:              m.Command.ValueStringPointer(),
		Args:                 stringListRequest(ctx, m.Args, &diags),
		RegistryID:           m.RegistryID.ValueStringPointer(),
		NetworkIDs:           tfutil.StringSetRequest(ctx, m.NetworkIDs, &diags),
		DetachDokployNetwork: m.DetachDokployNetwork.ValueBool(),
	}, diags
}

// environmentRequest builds the application.saveEnvironment body from the
// model. Every field comes from an attribute: this endpoint is dialect A, so
// each key is written on every call, and a hardcoded value here is a value
// the user's Dokploy UI setting is silently overwritten with. buildSecrets
// and createEnvFile were exactly that until wave 3.
func environmentRequest(id string, m resourceModel) client.SaveApplicationEnvironmentRequest {
	return client.SaveApplicationEnvironmentRequest{
		ApplicationID: id,
		Env:           m.Env.ValueStringPointer(),
		BuildArgs:     m.BuildArgs.ValueStringPointer(),
		BuildSecrets:  m.BuildSecrets.ValueStringPointer(),
		CreateEnvFile: m.CreateEnvFile.ValueBoolPointer(),
	}
}

// watchPathsRequest is the inverse: a null or unknown list means "no watch
// paths", which application.saveGitProvider/saveGithubProvider expect as an
// explicit JSON null, not an empty array.
func watchPathsRequest(ctx context.Context, list types.List, diags *diag.Diagnostics) *[]string {
	return stringListRequest(ctx, list, diags)
}

// stringListRequest is the inverse: a null or unknown list means "unset",
// which these endpoints expect as an explicit JSON null, not an empty array.
func stringListRequest(ctx context.Context, list types.List, diags *diag.Diagnostics) *[]string {
	if list.IsNull() || list.IsUnknown() {
		return nil
	}
	var items []string
	diags.Append(list.ElementsAs(ctx, &items, false)...)
	return &items
}

// setComputed copies server-computed fields, keeping planned values.
func setComputed(ctx context.Context, app *client.Application, m *resourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(app.ApplicationID)
	m.AppName = types.StringValue(app.AppName)
	m.AppNamePrefix = types.StringValue(tfutil.AppNamePrefix(app.AppName))
	m.Status = types.StringValue(app.ApplicationStatus)
	m.CreatedAt = types.StringValue(app.CreatedAt)
	m.RefreshToken = tfutil.StringOrNull(app.RefreshToken)
	// build is optional+computed: fill it from the server when the plan
	// left it unknown/null so state never holds an unknown value.
	if m.Build.IsUnknown() || m.Build.IsNull() {
		obj, d := flattenBuild(ctx, app)
		diags.Append(d...)
		m.Build = obj
	}
	return diags
}

func flattenBuild(ctx context.Context, app *client.Application) (types.Object, diag.Diagnostics) {
	return types.ObjectValueFrom(ctx, buildAttrTypes, buildModel{
		Type:             types.StringValue(app.BuildType),
		Dockerfile:       strOrNull(app.Dockerfile),
		ContextPath:      strOrNull(app.DockerContextPath),
		BuildStage:       strOrNull(app.DockerBuildStage),
		PublishDirectory: strOrNull(app.PublishDirectory),
		IsStaticSpa:      types.BoolValue(app.IsStaticSpa),
		HerokuVersion:    strOrNull(app.HerokuVersion),
		RailpackVersion:  strOrNull(app.RailpackVersion),
	})
}

// flatten maps the full API object into the model (Read/refresh); only the
// active source block is populated, the others become null.
func flatten(ctx context.Context, app *client.Application, m *resourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(app.ApplicationID)
	m.Name = types.StringValue(app.Name)
	m.Description = strOrNull(app.Description)
	m.EnvironmentID = types.StringValue(app.EnvironmentID)
	m.AppName = types.StringValue(app.AppName)
	m.AppNamePrefix = types.StringValue(tfutil.AppNamePrefix(app.AppName))
	m.ServerID = strOrNull(app.ServerID)
	m.Env = strOrNull(app.Env)
	m.BuildArgs = strOrNull(app.BuildArgs)
	m.BuildSecrets = strOrNull(app.BuildSecrets)
	m.CreateEnvFile = types.BoolValue(app.CreateEnvFile)
	m.EnableSubmodules = types.BoolValue(app.EnableSubmodules)
	m.AutoDeploy = types.BoolValue(app.AutoDeploy)
	m.Replicas = types.Int64Value(app.Replicas)
	m.CPULimit = strOrNull(app.CPULimit)
	m.MemoryLimit = strOrNull(app.MemoryLimit)
	m.CPUReservation = strOrNull(app.CPUReservation)
	m.MemoryReservation = strOrNull(app.MemoryReservation)
	m.Command = strOrNull(app.Command)
	m.Args = stringListValue(ctx, app.Args, &diags)
	m.RegistryID = strOrNull(app.RegistryID)
	m.WatchPaths = watchPathsValue(ctx, app.WatchPaths, &diags)
	m.Status = types.StringValue(app.ApplicationStatus)
	m.CreatedAt = types.StringValue(app.CreatedAt)
	m.RefreshToken = tfutil.StringOrNull(app.RefreshToken)
	m.AssignedTo = tfutil.StringOrNull(app.AssignedTo)
	m.NetworkIDs = tfutil.StringSetOrNull(ctx, app.NetworkIDs, &diags)
	m.DetachDokployNetwork = types.BoolValue(app.DetachDokployNetwork)
	m.Title = tfutil.StringOrKept(app.Title, m.Title)
	m.Subtitle = tfutil.StringOrKept(app.Subtitle, m.Subtitle)
	m.Icon = strOrNull(app.Icon)
	m.PreviewDeployments = flattenPreview(ctx, app, m.PreviewDeployments, &diags)
	m.Rollback = flattenRollback(ctx, app, m.Rollback, &diags)
	m.BuildServerID = strOrNull(app.BuildServerID)
	m.BuildRegistryID = strOrNull(app.BuildRegistryID)
	m.CleanCache = types.BoolValue(app.CleanCache)
	m.DropBuildPath = strOrNull(app.DropBuildPath)
	swarmBlock, swarmDiags := swarm.Flatten(ctx, app.Swarm, m.Swarm)
	diags.Append(swarmDiags...)
	m.Swarm = swarmBlock

	m.Github = types.ObjectNull(githubAttrTypes)
	m.Git = types.ObjectNull(gitAttrTypes)
	m.Docker = types.ObjectNull(dockerAttrTypes)
	m.Gitlab = types.ObjectNull(gitlabAttrTypes)
	m.Bitbucket = types.ObjectNull(bitbucketAttrTypes)
	m.Gitea = types.ObjectNull(giteaAttrTypes)
	m.AzureDevops = types.ObjectNull(azureDevopsAttrTypes)
	switch app.SourceType {
	case "azure-devops":
		obj, d := types.ObjectValueFrom(ctx, azureDevopsAttrTypes, azureDevopsModel{
			AzureDevopsID: strOrNull(app.AzureDevopsID),
			Project:       strOrNull(app.AzureDevopsProject),
			Repository:    strOrNull(app.AzureDevopsRepository),
			Branch:        strOrNull(app.AzureDevopsBranch),
			BuildPath:     strOrNull(app.AzureDevopsBuildPath),
		})
		diags.Append(d...)
		m.AzureDevops = obj
	case "gitlab":
		obj, d := types.ObjectValueFrom(ctx, gitlabAttrTypes, gitlabModel{
			GitlabID:      strOrNull(app.GitlabID),
			Owner:         strOrNull(app.GitlabOwner),
			Repository:    strOrNull(app.GitlabRepository),
			Branch:        strOrNull(app.GitlabBranch),
			BuildPath:     strOrNull(app.GitlabBuildPath),
			ProjectID:     types.Int64PointerValue(app.GitlabProjectID),
			PathNamespace: strOrNull(app.GitlabPathNamespace),
		})
		diags.Append(d...)
		m.Gitlab = obj
	case "bitbucket":
		obj, d := types.ObjectValueFrom(ctx, bitbucketAttrTypes, bitbucketModel{
			BitbucketID:    strOrNull(app.BitbucketID),
			Owner:          strOrNull(app.BitbucketOwner),
			Repository:     strOrNull(app.BitbucketRepository),
			RepositorySlug: strOrNull(app.BitbucketRepositorySlug),
			Branch:         strOrNull(app.BitbucketBranch),
			BuildPath:      strOrNull(app.BitbucketBuildPath),
		})
		diags.Append(d...)
		m.Bitbucket = obj
	case "gitea":
		obj, d := types.ObjectValueFrom(ctx, giteaAttrTypes, giteaModel{
			GiteaID:    strOrNull(app.GiteaID),
			Owner:      strOrNull(app.GiteaOwner),
			Repository: strOrNull(app.GiteaRepository),
			Branch:     strOrNull(app.GiteaBranch),
			BuildPath:  strOrNull(app.GiteaBuildPath),
		})
		diags.Append(d...)
		m.Gitea = obj
	case "github":
		obj, d := types.ObjectValueFrom(ctx, githubAttrTypes, githubModel{
			Owner:       strOrNull(app.Owner),
			Repository:  strOrNull(app.Repository),
			Branch:      strOrNull(app.Branch),
			BuildPath:   strOrNull(app.BuildPath),
			GithubID:    strOrNull(app.GithubID),
			TriggerType: types.StringValue(app.TriggerType),
			TriggerTags: tfutil.StringListOrNull(ctx, app.TriggerTags, &diags),
		})
		diags.Append(d...)
		m.Github = obj
	case "git":
		obj, d := types.ObjectValueFrom(ctx, gitAttrTypes, gitModel{
			URL:       strOrNull(app.CustomGitURL),
			Branch:    strOrNull(app.CustomGitBranch),
			BuildPath: strOrNull(app.CustomGitBuildPath),
			SSHKeyID:  strOrNull(app.CustomGitSSHKeyID),
		})
		diags.Append(d...)
		m.Git = obj
	case "docker":
		obj, d := types.ObjectValueFrom(ctx, dockerAttrTypes, dockerModel{
			Image:       strOrNull(app.DockerImage),
			Username:    strOrNull(app.Username),
			Password:    strOrNull(app.Password),
			RegistryURL: strOrNull(app.RegistryURL),
		})
		diags.Append(d...)
		m.Docker = obj
	}
	obj, d := flattenBuild(ctx, app)
	diags.Append(d...)
	m.Build = obj
	return diags
}
