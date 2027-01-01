package application

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
	"github.com/vanillauys/terraform-provider-dokploy/internal/deploy"
	"github.com/vanillauys/terraform-provider-dokploy/internal/swarm"
	"github.com/vanillauys/terraform-provider-dokploy/internal/tfutil"
)

var (
	_ resource.Resource                     = (*applicationResource)(nil)
	_ resource.ResourceWithConfigure        = (*applicationResource)(nil)
	_ resource.ResourceWithImportState      = (*applicationResource)(nil)
	_ resource.ResourceWithConfigValidators = (*applicationResource)(nil)
	_ resource.ResourceWithModifyPlan       = (*applicationResource)(nil)
)

type applicationResource struct {
	client *client.Client
	waiter deploy.Waiter
}

func NewResource() resource.Resource { return &applicationResource{} }

// ConfigValidators enforces the exactly-one-of source contract at the
// resource level (spec §5.4: exactly-one-of source blocks).
func (r *applicationResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(
			path.MatchRoot("github"),
			path.MatchRoot("gitlab"),
			path.MatchRoot("bitbucket"),
			path.MatchRoot("gitea"),
			path.MatchRoot("azure_devops"),
			path.MatchRoot("git"),
			path.MatchRoot("docker"),
		),
		swarm.ReplicasConflict(),
		railpackVersion{},
	}
}

// railpackVersion demands build.railpack_version for the build type railpack.
// The provider sends an omitted version as null, and Dokploy then builds with
// the image tag "vnull" (utils/builders/railpack.ts, v0.32.1). An application
// with a docker source has no build, so the type has no effect there.
type railpackVersion struct{}

func (railpackVersion) Description(context.Context) string {
	return "build.railpack_version is required for the build type railpack."
}

func (v railpackVersion) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (railpackVersion) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	build := path.Root("build")
	var buildType, version types.String
	var docker types.Object
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("docker"), &docker)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, build.AtName("type"), &buildType)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, build.AtName("railpack_version"), &version)...)
	if docker.IsNull() && buildType.ValueString() == "railpack" && version.IsNull() {
		resp.Diagnostics.AddAttributeError(build.AtName("railpack_version"), "Missing Railpack version",
			"The build type `railpack` needs `railpack_version`, for example `0.15.4`: Dokploy has no fallback, and each build fails without it.")
	}
}

func (r *applicationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_application"
}

// sourceChoice ends the description of each source block.
const sourceChoice = "Set exactly one of `github`, `gitlab`, `bitbucket`, `gitea`, `azure_devops`, `git`, or `docker`."

func (r *applicationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:      true,
			Description:   "Application id.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"name":        schema.StringAttribute{Required: true, Description: "Display name of the application."},
		"description": schema.StringAttribute{Optional: true, Description: "Free-form description."},
		"environment_id": schema.StringAttribute{
			Required: true,
			Description: "Id of the environment that holds this application. Use `dokploy_project.production_environment_id` for the default environment. " +
				tfutil.EnvironmentMoveNote,
		},
		"app_name":        tfutil.AppNameAttribute(),
		"app_name_prefix": tfutil.AppNamePrefixAttribute(),
		"server_id": schema.StringAttribute{
			Optional:      true,
			Description:   "Id of the remote server that runs the application. Defaults to the Dokploy host. A change replaces the application.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"github": schema.SingleNestedAttribute{
			Optional:    true,
			Description: "GitHub App source. " + sourceChoice + " Configure the GitHub provider (`github_id`) in Dokploy under Settings > Git before you use this block.",
			Attributes: map[string]schema.Attribute{
				"owner":      schema.StringAttribute{Required: true, Description: "Repository owner: a user or an organization."},
				"repository": schema.StringAttribute{Required: true, Description: "Repository name."},
				"branch":     schema.StringAttribute{Required: true, Description: "Branch to deploy."},
				"build_path": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("/"), Description: "Path inside the repository to build from. Defaults to `/`."},
				"github_id":  schema.StringAttribute{Required: true, Description: "Id of the GitHub provider in Dokploy."},
				"trigger_type": schema.StringAttribute{
					Optional: true, Computed: true, Default: stringdefault.StaticString("push"),
					Description: "The git event that starts an auto-deploy: `push` or `tag`. Defaults to `push`.",
					Validators:  []validator.String{stringvalidator.OneOf("push", "tag")},
				},
				"trigger_tags": tfutil.TriggerTagsAttribute(),
			},
		},
		"git": schema.SingleNestedAttribute{
			Optional:    true,
			Description: "Plain git source: any repository that the server can reach over HTTPS or SSH. " + sourceChoice,
			Attributes: map[string]schema.Attribute{
				"url":        schema.StringAttribute{Required: true, Description: "Clone URL."},
				"branch":     schema.StringAttribute{Required: true, Description: "Branch to deploy."},
				"build_path": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("/"), Description: "Path inside the repository to build from. Defaults to `/`."},
				"ssh_key_id": schema.StringAttribute{Optional: true, Description: "Id of a Dokploy SSH key, for private repositories."},
			},
		},
		"docker": schema.SingleNestedAttribute{
			Optional:    true,
			Description: "Docker image source. Dokploy pulls the image and does not build it. " + sourceChoice,
			Attributes: map[string]schema.Attribute{
				"image":        schema.StringAttribute{Required: true, Description: "Image reference, for example `nginx:1.27`."},
				"username":     schema.StringAttribute{Optional: true, Description: "Registry username for private images."},
				"password":     schema.StringAttribute{Optional: true, Sensitive: true, Description: "Registry password for private images."},
				"registry_url": schema.StringAttribute{Optional: true, Description: "Registry URL for private registries."},
			},
		},
		"gitlab": tfutil.ForgeSourceBlock("gitlab", "GitLab",
			"GitLab source, through a `dokploy_gitlab_provider`. "+sourceChoice+" The provider must be authorized in the Dokploy UI before a deploy can clone from it.",
			map[string]schema.Attribute{
				"owner":      schema.StringAttribute{Required: true, Description: "Owner of the project: a user or a group."},
				"repository": schema.StringAttribute{Required: true, Description: "Project name."},
				"build_path": tfutil.BuildPathAttribute(),
				"project_id": schema.Int64Attribute{Required: true, Description: "Numeric GitLab project id, shown on the project's settings page."},
				"path_namespace": schema.StringAttribute{
					Required:    true,
					Description: "Full path of the project, for example `my-group/my-project`. GitLab addresses a project by it.",
				},
			}),
		"bitbucket": tfutil.ForgeSourceBlock("bitbucket", "Bitbucket",
			"Bitbucket source, through a `dokploy_bitbucket_provider`. "+sourceChoice,
			map[string]schema.Attribute{
				"owner":           schema.StringAttribute{Required: true, Description: "Workspace or user that owns the repository."},
				"repository_slug": schema.StringAttribute{Required: true, Description: "Repository slug, the last part of the repository URL. It usually equals the repository name in lowercase."},
				"build_path":      tfutil.BuildPathAttribute(),
			}),
		"gitea": tfutil.ForgeSourceBlock("gitea", "Gitea",
			"Gitea source, through a `dokploy_gitea_provider`. "+sourceChoice+" The provider must be authorized in the Dokploy UI before a deploy can clone from it.",
			map[string]schema.Attribute{
				"owner":      schema.StringAttribute{Required: true, Description: "Owner of the repository: a user or an organization."},
				"build_path": tfutil.BuildPathAttribute(),
			}),
		"azure_devops": tfutil.ForgeSourceBlock("azure_devops", "Azure DevOps",
			"Azure DevOps source, through a `dokploy_azure_devops_provider`. "+sourceChoice+
				" Dokploy does not apply `watch_paths` to this source. Dokploy v0.31.13 added this block.",
			map[string]schema.Attribute{
				"project":    schema.StringAttribute{Required: true, Description: "Azure DevOps project that holds the repository."},
				"build_path": tfutil.BuildPathAttribute(),
			}),
		"build": schema.SingleNestedAttribute{
			Optional: true,
			Computed: true,
			// THE root cause of the "perpetual non-empty plan" this resource
			// showed during Task 12 (re-diagnosed empirically 2026-07-25, see
			// task-12-report.md "Fix round 1"). When config omits `build`,
			// terraform core's objchange proposes null for a nested-type
			// attribute rather than carrying the prior object forward. That
			// alone makes the proposed plan differ from prior state, which
			// opens the gate in the framework's PlanResourceChange
			// (fwserver/server_planresourcechange.go:200) guarding
			// MarkComputedNilsAsUnknown — and that pass then marks EVERY
			// Computed attribute with a null *config* value unknown
			// (ibid. :252/:466/:471), sweeping up status, created_at,
			// app_name and id as collateral. Restoring `build` from state
			// here keeps the whole chain from starting (spec §5.6
			// convergence). Verified: with `build` set in config the plan is
			// empty even with no modifier on status at all.
			PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
			Description:   "Build settings. The server default is `nixpacks`.",
			Attributes: map[string]schema.Attribute{
				"type": schema.StringAttribute{
					Required: true,
					Description: "Build type: one of `nixpacks`, `dockerfile`, `heroku_buildpacks`, `paketo_buildpacks`, `static`, `railpack`. " +
						"`heroku_buildpacks` and `railpack` take a builder version: `heroku_version` is optional, and `railpack_version` is required. " +
						"If you omit `heroku_version`, the provider clears any version from the Dokploy UI.",
					Validators: []validator.String{
						stringvalidator.OneOf("nixpacks", "dockerfile", "heroku_buildpacks", "paketo_buildpacks", "static", "railpack"),
					},
				},
				"dockerfile": schema.StringAttribute{Optional: true, Description: "Dockerfile path relative to the `build_path` of the source, for build type `dockerfile`. If you omit it, Dokploy uses `Dockerfile`."},
				"context_path": schema.StringAttribute{
					Optional: true,
					Description: "Docker build context path, relative to the repository root. If you leave it unset, " +
						"Dokploy v0.30.6 and later build from the directory that holds the Dockerfile. Dokploy v0.30.5 " +
						"and earlier build from the repository root. Set it to `.` to keep the repository root as the " +
						"context on every release.",
				},
				"build_stage":       schema.StringAttribute{Optional: true, Description: "Target stage of a multi-stage Dockerfile, for build type `dockerfile`."},
				"publish_directory": schema.StringAttribute{Optional: true, Description: "Directory with the static files that NGINX serves, for build types `static` and `nixpacks`. For `static`, it defaults to the build path. For `nixpacks`, omit it to run the application itself."},
				"is_static_spa": schema.BoolAttribute{
					Optional: true, Computed: true, Default: booldefault.StaticBool(false),
					Description: "Serve the static files as a single-page application: an unknown path returns `index.html`. " +
						"Applies to build type `static`, and to `nixpacks` with a `publish_directory`. Defaults to `false`.",
				},
				"heroku_version": schema.StringAttribute{
					Optional:    true,
					Description: "Builder version for build type `heroku_buildpacks`. If you omit it, Dokploy uses `24`.",
				},
				"railpack_version": schema.StringAttribute{
					Optional: true,
					Description: "Railpack version for build type `railpack`, for example `0.15.4`. Required for this build type: " +
						"Dokploy has no fallback at build time for an omitted version.",
				},
			},
		},
		"env": schema.StringAttribute{
			Optional: true,
			Description: "Environment variables in the native Dokploy multiline `KEY=value` format. Use Terraform sensitive variables for secret values. " +
				"The provider writes `build_secrets` in the same request, so an omitted `build_secrets` clears the value on the server. Set `build_secrets` explicitly to keep it.",
		},
		"build_args": schema.StringAttribute{
			Optional:    true,
			Description: "Build-time arguments in the same multiline format, for build type `dockerfile`.",
		},
		"build_secrets": schema.StringAttribute{
			Optional:  true,
			Sensitive: true,
			Description: "Build-time secrets in the same multiline `KEY=value` format, for build type `dockerfile`. Docker mounts them during the build and does not store them in the image. " +
				"If you omit this attribute, the provider clears any value from the Dokploy UI. An omitted value and `\"\"` read back the same, so omit the attribute to clear it.",
		},
		"create_env_file": schema.BoolAttribute{
			Optional: true, Computed: true, Default: booldefault.StaticBool(true),
			Description: "Write the environment variables to a `.env` file next to the Dockerfile, for build type `dockerfile`. " +
				"Dokploy writes no file if `build.publish_directory` is set. Defaults to `true`.",
		},
		"watch_paths": schema.ListAttribute{
			Optional:    true,
			ElementType: types.StringType,
			Description: "Glob paths that start an auto-deploy when they change. Applies to the `github`, `gitlab`, `bitbucket`, `gitea`, and `git` sources. " +
				"Dokploy ignores it for `azure_devops`, for `docker`, and for a tag trigger. " +
				"If you omit it, the provider clears any value from the Dokploy UI.",
		},
		"auto_deploy": schema.BoolAttribute{
			Optional: true, Computed: true, Default: booldefault.StaticBool(true),
			Description: "Redeploy automatically when Dokploy receives a webhook for the configured branch or tag. Defaults to `true`.",
		},
		"replicas": schema.Int64Attribute{
			Optional: true, Computed: true, Default: int64default.StaticInt64(1),
			Description: "Number of container replicas. Defaults to `1`. " +
				"If `swarm.mode` is set, Dokploy uses the mode and ignores this attribute. Set `replicas` or `swarm.mode`, not both: the provider rejects the pair at plan time.",
		},
		"cpu_limit": schema.StringAttribute{
			Optional:    true,
			Description: "Hard CPU limit in nano-CPUs, as a whole number in a string: `\"1000000000\"` is one CPU, `\"500000000\"` half a CPU. Dokploy reads the value with `parseInt`, so a Docker-style value such as `500m` counts as 500 nano-CPUs and a fraction such as `0.5` sets no limit. Use a whole number.",
		},
		"memory_limit": schema.StringAttribute{
			Optional:    true,
			Description: "Hard memory limit in bytes, as a whole number in a string: `\"536870912\"` is 512 MiB. Dokploy reads the value with `parseInt`, so a Docker-style suffix such as `512m` deploys as 512 bytes and a fraction such as `0.5` sets no limit. Use a whole number.",
		},
		"cpu_reservation": schema.StringAttribute{
			Optional:    true,
			Description: "Reserved CPU in nano-CPUs, as a whole number in a string: `\"250000000\"` is a quarter CPU. Dokploy reads the value with `parseInt`, so a Docker-style value such as `500m` counts as 500 nano-CPUs and a fraction such as `0.5` sets no limit. Use a whole number.",
		},
		"memory_reservation": schema.StringAttribute{
			Optional:    true,
			Description: "Reserved memory in bytes, as a whole number in a string: `\"268435456\"` is 256 MiB. Dokploy reads the value with `parseInt`, so a Docker-style suffix such as `512m` deploys as 512 bytes and a fraction such as `0.5` sets no limit. Use a whole number.",
		},
		"command": schema.StringAttribute{
			Optional:    true,
			Description: "Override the container entrypoint. Dokploy splits the value at each space. Put an argument that contains a space in `args`.",
		},
		"args": schema.ListAttribute{
			Optional:    true,
			ElementType: types.StringType,
			Description: "Arguments for the container command.",
		},
		"registry_id": schema.StringAttribute{
			Optional:    true,
			Description: "Id of the Dokploy registry that receives the built images. Use the `id` of a `dokploy_registry` resource.",
		},
		"enable_submodules": schema.BoolAttribute{
			Optional: true, Computed: true, Default: booldefault.StaticBool(false),
			Description: "Check out git submodules with the clone. Applies to each source except `docker`. Defaults to `false`.",
		},
		"network_ids": schema.SetAttribute{
			Optional:    true,
			ElementType: types.StringType,
			Description: "Ids of the Dokploy network records to attach this application to. " +
				"Each network must use the `overlay` driver: Dokploy ignores a `bridge` network without an error. " +
				"The attachment applies on the next deploy. Omit it to keep only the default `dokploy-network`. " +
				"An empty set is not valid. Omit the attribute instead.",
			Validators: []validator.Set{setvalidator.SizeAtLeast(1)},
		},
		"detach_dokploy_network": schema.BoolAttribute{
			Optional: true, Computed: true, Default: booldefault.StaticBool(false),
			Description: "Detach the shared `dokploy-network` from this application. Defaults to `false`. " +
				"Without `network_ids`, the application then has no shared network, so Traefik cannot reach it. A change applies on the next deploy.",
		},
		"title": schema.StringAttribute{
			DeprecationMessage: tfutil.RemovedInDokployV032,
			Optional:           true,
			Description: "Display title in the Dokploy UI. Omit it to show the name. Dokploy v0.32.0 removed this field: " +
				"on v0.32.0 or later the value stays in the Terraform state only.",
		},
		"subtitle": schema.StringAttribute{
			DeprecationMessage: tfutil.RemovedInDokployV032,
			Optional:           true,
			Description: "Display subtitle in the Dokploy UI. Dokploy v0.32.0 removed this field: on v0.32.0 or later the " +
				"value stays in the Terraform state only.",
		},
		"icon": schema.StringAttribute{
			Optional:    true,
			Description: "Service icon for the Dokploy UI: an `https://` link or an image as a `data:image/` URI, up to 2 MB. Dokploy v0.32.2 or later rejects any other value, such as an icon name.",
		},
		// preview_deployments and rollback are plain Optional, like the
		// source blocks, for the reason given on `build`: an Optional+Computed
		// nested attribute makes every config-null Computed attribute unknown
		// on plan. See settings.go for the null-block semantics.
		"preview_deployments": schema.SingleNestedAttribute{
			Optional: true,
			Description: "Preview deployments: Dokploy deploys each pull request of a GitHub source to its own URL under `wildcard`. " +
				"The block holds the settings. To create a preview deployment of one branch or tag from Terraform, use `dokploy_preview_deployment`. " +
				"Omit the block to write the Dokploy defaults, which keep previews off.",
			Attributes: map[string]schema.Attribute{
				"enabled": schema.BoolAttribute{
					Optional: true, Computed: true, Default: booldefault.StaticBool(false),
					Description: "Create a preview deployment for each pull request. Defaults to `false`.",
				},
				"env": schema.StringAttribute{
					Optional:    true,
					Description: "Environment variables for the preview deployments, in the native Dokploy multiline `KEY=value` format.",
				},
				"build_args": schema.StringAttribute{
					Optional:    true,
					Description: "Build-time arguments for the preview deployments, in the same multiline format.",
				},
				"build_secrets": schema.StringAttribute{
					Optional:  true,
					Sensitive: true,
					Description: "Build-time secrets for the preview deployments, in the same multiline format. Set this attribute or `build_secrets_wo`. " +
						"If you omit both, the provider clears any value from the Dokploy UI.",
				},
				"certificate_type": schema.StringAttribute{
					Optional: true, Computed: true, Default: stringdefault.StaticString("none"),
					Description: "Certificate strategy for the preview domains: `letsencrypt`, `none`, or `custom`. Defaults to `\"none\"`.",
					Validators:  []validator.String{stringvalidator.OneOf("letsencrypt", "none", "custom")},
				},
				"custom_cert_resolver": schema.StringAttribute{
					Optional:    true,
					Description: "Name of a certificate resolver in the Traefik configuration, for `certificate_type = \"custom\"`.",
				},
				"https": schema.BoolAttribute{
					Optional: true, Computed: true, Default: booldefault.StaticBool(false),
					Description: "Serve the preview domains over HTTPS. Defaults to `false`.",
				},
				"labels": schema.ListAttribute{
					Optional:    true,
					ElementType: types.StringType,
					Description: "Labels of the pull requests that get a preview, for example `preview`. A pull request needs one of the labels. " +
						"Omit it to deploy a preview for each pull request. An empty list is not valid. Omit the attribute instead.",
					Validators: []validator.List{listvalidator.SizeAtLeast(1)},
				},
				"limit": schema.Int64Attribute{
					Optional: true, Computed: true, Default: int64default.StaticInt64(3),
					Description: "Maximum number of preview deployments that exist at once. Defaults to `3`.",
					Validators:  []validator.Int64{int64validator.AtLeast(1)},
				},
				"path": schema.StringAttribute{
					Optional: true, Computed: true, Default: stringdefault.StaticString("/"),
					Description: "External path that the preview domains match. Defaults to `\"/\"`.",
					Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
				},
				"port": schema.Int64Attribute{
					Optional: true, Computed: true, Default: int64default.StaticInt64(3000),
					Description: "Container port that the preview domains forward to. Defaults to `3000`.",
					Validators:  []validator.Int64{int64validator.Between(1, 65535)},
				},
				"require_collaborator_permissions": schema.BoolAttribute{
					Optional: true, Computed: true, Default: booldefault.StaticBool(true),
					Description: "Deploy a preview only for pull requests from repository collaborators. Defaults to `true`.",
				},
				"wildcard": schema.StringAttribute{
					Optional: true,
					Description: "Wildcard host for the preview domains, for example `*.preview.example.com`. Dokploy generates one host per pull request under it. " +
						"If you omit it, Dokploy generates a host under `sslip.io` that contains the server IP address.",
				},
				"isolated_volumes": schema.BoolAttribute{
					Optional: true,
					Description: "`true` gives each preview its own empty volumes and skips the bind mounts. `false` lets the previews " +
						"share the data of the application. If you omit it, the application keeps its current value: `true` for an " +
						"application that Dokploy v0.32.0 or later created, and `false` for an older one. If you remove it from the " +
						"configuration, the provider writes `true`. Dokploy v0.32.0 added this attribute.",
				},
			},
		},
		"rollback": schema.SingleNestedAttribute{
			Optional: true,
			Description: "Rollback settings: Dokploy pushes the image of each deploy to a registry, so that the UI can roll the application back to it. " +
				"The rollback itself is imperative, and this provider does not manage it. Omit the block to write the Dokploy defaults, which keep rollbacks off.",
			Attributes: map[string]schema.Attribute{
				"enabled": schema.BoolAttribute{
					Optional: true, Computed: true, Default: booldefault.StaticBool(false),
					Description: "Keep the image of each deploy for a rollback. It has an effect only together with `registry_id`. Defaults to `false`.",
				},
				"registry_id": schema.StringAttribute{
					Optional:    true,
					Description: "Id of the `dokploy_registry` that stores the rollback images. Without it, Dokploy keeps no image for a rollback.",
				},
			},
		},
		"build_server_id": schema.StringAttribute{
			Optional:    true,
			Description: "Id of the `dokploy_server` with `server_type = \"build\"` that builds the image. Omit it to build on the server that runs the application.",
		},
		"build_registry_id": schema.StringAttribute{
			Optional: true,
			Description: "Id of the `dokploy_registry` through which a build server hands the image to the application server. Set it together with `build_server_id`. " +
				"Without `build_registry_id` or `registry_id`, the image stays on the build server.",
		},
		"clean_cache": schema.BoolAttribute{
			Optional: true, Computed: true, Default: booldefault.StaticBool(false),
			Description: "Build without the Docker layer cache. Defaults to `false`.",
		},
		"drop_build_path": schema.StringAttribute{
			Optional:    true,
			Description: "Path inside the uploaded archive to build from, for the drag-and-drop source of the Dokploy UI. It has no effect on the sources of this resource.",
		},
		// status deliberately has NO UseStateForUnknown. It is genuinely
		// server-mutable: a deploy moves it (idle -> running -> done), so
		// pinning the prior value into the plan as a *known* value makes
		// Terraform core reject the apply with "Provider produced
		// inconsistent result after apply" the moment the post-apply status
		// differs (e.g. create with deploy_on_change = false leaves "idle",
		// then an image change with deploy_on_change = true leaves "done").
		// Framework providers get none of the legacy SDK's suppression of
		// that check. ModifyPlan below restores the prior value only when
		// the apply would be a no-op anyway — see there.
		"status": schema.StringAttribute{
			Computed:    true,
			Description: "Application status from Dokploy.",
		},
		// created_at is immutable server-side, so pinning it is safe and
		// keeps it out of the MarkComputedNilsAsUnknown sweep described on
		// `build` above.
		"created_at": schema.StringAttribute{
			Computed:      true,
			Description:   "Creation timestamp from the server.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"refresh_token": tfutil.RefreshTokenAttribute("deploy"),
		"assigned_to":   tfutil.AssignedToAttribute(),
	}
	attrs["swarm"] = swarm.Attribute()
	for k, v := range tfutil.DeployAttributes() {
		attrs[k] = v
	}
	// The write-only pair of preview_deployments.build_secrets sits inside
	// the block. The server returns the secret in cleartext, and the update
	// body carries every field on every call, so the configured write-only
	// value goes out on each update; SentOnEveryUpdate words it so.
	preview := attrs["preview_deployments"].(schema.SingleNestedAttribute)
	for name, attr := range tfutil.WriteOnlyCompanions("build_secrets", tfutil.WriteOnlyOptions{Nested: true, SentOnEveryUpdate: true}) {
		preview.Attributes[name] = attr
	}
	attrs["preview_deployments"] = preview
	resp.Schema = schema.Schema{
		Description: "An application service in a Dokploy environment. One resource manages the source, the build settings, and the environment variables.\n\n" +
			"~> **Terraform owns the whole application.** An apply of this resource rewrites the source, build, and environment configuration of the application. " +
			"The next apply therefore replaces each of those settings that changed in the Dokploy UI. Manage an application in Terraform or in the UI, not in both.\n\n" +
			"When `deploy_on_change` is `true`, a change to the source, the build settings, the environment variables, the networks, or `swarm` starts a deploy. " +
			"The same applies to `replicas`, `command`, `args`, a CPU or memory limit or reservation, a registry, and the build server.",
		Attributes: attrs,
	}
}

// ModifyPlan settles `status` when — and only when — the apply would
// otherwise change nothing.
//
// Background: `status` is Computed with a null config, so the framework's
// MarkComputedNilsAsUnknown pass marks it unknown on any plan where core's
// proposed state already differs from prior state (see the comment on the
// `build` attribute for the full chain). Left alone that produces a
// permanent "status = idle -> (known after apply)" diff — the resource
// never converges (spec §5.6).
//
// The obvious cure, stringplanmodifier.UseStateForUnknown(), is wrong here:
// it writes the prior status into the plan as a *known* value, and Terraform
// core then requires the post-apply value to match it exactly or fails the
// apply with "Provider produced inconsistent result after apply". `status`
// is server-mutable, so that is reachable in normal use.
//
// Restoring it only when every other attribute is already identical is safe
// by construction: the resulting plan equals prior state, so core computes a
// no-op and never calls ApplyResourceChange at all — there is no post-apply
// value to be inconsistent with. Whenever anything genuinely changes,
// `status` stays unknown and the apply may write whatever the server
// reports. Resource-level ModifyPlan runs after all attribute plan
// modifiers (fwserver/server_planresourcechange.go:293 then :347), so
// `build`/`created_at`/`app_name`/`id` have already been restored from
// state by the time this comparison happens.
func (r *applicationResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return // create or destroy: nothing to carry forward
	}
	var plan, state resourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !unchangedExceptStatus(plan, state) {
		return
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("status"), state.Status)...)
}

func (r *applicationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := tfutil.ClientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

func (r *applicationResource) persistPartial(ctx context.Context, resp *resource.CreateResponse, m resourceModel, step string, err error) {
	if m.AppName.IsUnknown() {
		m.AppName = types.StringNull()
	}
	if m.AppNamePrefix.IsUnknown() {
		m.AppNamePrefix = types.StringNull()
	}
	if m.Build.IsUnknown() {
		m.Build = types.ObjectNull(buildAttrTypes)
	}
	m.Status = types.StringNull()
	m.CreatedAt = types.StringNull()
	m.RefreshToken = types.StringNull()
	if m.AssignedTo.IsUnknown() {
		m.AssignedTo = types.StringNull()
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	resp.Diagnostics.AddError(
		fmt.Sprintf("Application created, but %s failed", step),
		fmt.Sprintf("application %s exists on the server; %s failed: %s. The next apply will converge.", m.ID.ValueString(), step, err),
	)
}

// diagsError renders diagnostics as a human-readable error. Formatting the
// diag.Diagnostics value itself with %v dumps Go struct internals
// (`[{{} summary detail}]`) straight into a Terraform error message.
func diagsError(d diag.Diagnostics) error {
	msgs := make([]string, 0, len(d))
	for _, entry := range d {
		msg := entry.Summary()
		if detail := entry.Detail(); detail != "" {
			msg += ": " + detail
		}
		msgs = append(msgs, msg)
	}
	if len(msgs) == 0 {
		return errors.New("unknown error")
	}
	return errors.New(strings.Join(msgs, "; "))
}

// saveSource pushes whichever source block is set to the matching save*
// endpoint. Returns the step label for error reporting.
func (r *applicationResource) saveSource(ctx context.Context, id string, m resourceModel) (string, error) {
	switch {
	case !m.Github.IsNull():
		req, d := githubRequest(ctx, id, m)
		if d.HasError() {
			return "reading the github block", diagsError(d)
		}
		return "saving the github source", r.client.SaveGithubProvider(ctx, req)
	case !m.Git.IsNull():
		req, d := gitRequest(ctx, id, m)
		if d.HasError() {
			return "reading the git block", diagsError(d)
		}
		return "saving the git source", r.client.SaveGitProvider(ctx, req)
	case !m.Docker.IsNull():
		req, d := dockerRequest(ctx, id, m)
		if d.HasError() {
			return "reading the docker block", diagsError(d)
		}
		return "saving the docker source", r.client.SaveDockerProvider(ctx, req)
	case !m.Gitlab.IsNull():
		req, d := gitlabRequest(ctx, id, m)
		if d.HasError() {
			return "reading the gitlab block", diagsError(d)
		}
		return "saving the gitlab source", r.client.SaveGitlabProvider(ctx, req)
	case !m.Bitbucket.IsNull():
		req, d := bitbucketRequest(ctx, id, m)
		if d.HasError() {
			return "reading the bitbucket block", diagsError(d)
		}
		return "saving the bitbucket source", r.client.SaveBitbucketProvider(ctx, req)
	case !m.Gitea.IsNull():
		req, d := giteaRequest(ctx, id, m)
		if d.HasError() {
			return "reading the gitea block", diagsError(d)
		}
		return "saving the gitea source", r.client.SaveGiteaProvider(ctx, req)
	case !m.AzureDevops.IsNull():
		req, d := azureDevopsRequest(ctx, id, m)
		if d.HasError() {
			return "reading the azure_devops block", diagsError(d)
		}
		return "saving the azure_devops source", r.client.SaveAzureDevopsProvider(ctx, req)
	}
	return "", nil
}

func (r *applicationResource) saveBuild(ctx context.Context, id string, m resourceModel) error {
	if m.Build.IsNull() || m.Build.IsUnknown() {
		return nil
	}
	req, d := buildTypeRequest(ctx, id, m)
	if d.HasError() {
		return diagsError(d)
	}
	return r.client.SaveBuildType(ctx, req)
}

// newestDeploymentID reports the id of the application's most recent
// deployment. Best-effort: an empty id means "unknown", never an error.
func (r *applicationResource) newestDeploymentID(ctx context.Context, id string) string {
	if ds, err := r.client.ListDeployments(ctx, "application", id); err == nil && len(ds) > 0 {
		return ds[0].DeploymentID
	}
	return ""
}

// fetchStatus builds the poll function for the deploy waiter.
//
// priorDeploymentID is the newest deployment id observed BEFORE the deploy
// call was fired, and it closes a real hole: `applicationStatus` describes the
// most recent deploy, so on an update the value going in is already "done"
// from the *previous* deploy. A poll that lands before the server has moved it
// would read that stale "done", the waiter would return success, and the apply
// would report a deploy that never ran. Gating on "a deployment id we have not
// seen before" makes the check causal instead of timing-dependent: the id can
// only change because this deploy created a record. On create the id is empty
// (no deployments yet), so the gate is inert and the first poll is trusted.
//
// The deploy endpoint only adds a job to a queue (v0.32.1), so the first polls
// can still see the previous deploy.
//
// Deployment history is read at most twice per wait, not once per poll as
// before: once for the gate (which then latches) and once more only if the
// status is "error", where the id is actually used in the diagnostic. A
// three-minute build used to spend ~72 extra GETs here purely to build an
// error message it never emitted, against an API that rate-limits keys
// server-side (see acceptance/bootstrap.sh).
func (r *applicationResource) fetchStatus(id, priorDeploymentID string) deploy.Fetch {
	started := priorDeploymentID == ""
	return func(ctx context.Context) (deploy.Status, string, error) {
		if !started {
			ds, derr := r.client.ListDeployments(ctx, "application", id)
			// Fail open. If the history cannot be read we have no way to gate,
			// and hanging until the deployment_timeout would turn a transient
			// read failure into a failed apply on a deploy that succeeded.
			started = derr != nil || len(ds) == 0 || ds[0].DeploymentID != priorDeploymentID
			if !started {
				// Still the previous deploy's record: whatever status says, it
				// is not about the deploy we are waiting on. Report a
				// non-terminal status so the waiter keeps polling.
				return deploy.StatusRunning, "", nil
			}
		}
		// Read the status after the gate, never before it. The Dokploy worker
		// sets "running" and then creates the deployment row, so a status read
		// after the new row is about this deploy. A status read before it can
		// be the "done" of the previous one.
		app, err := r.client.GetApplication(ctx, id)
		if err != nil {
			return "", "", err
		}
		status := deploy.Status(app.ApplicationStatus)
		if status != deploy.StatusError {
			return status, "", nil
		}
		return status, r.newestDeploymentID(ctx, id), nil
	}
}

func (r *applicationResource) deployAndWait(ctx context.Context, plan *resourceModel) error {
	timeout, err := tfutil.ParseTimeout(plan.DeploymentTimeout)
	if err != nil {
		return fmt.Errorf("invalid deployment_timeout: %w", err)
	}
	id := plan.ID.ValueString()
	// Captured before the deploy is fired, so the waiter can tell this
	// deploy's outcome from the previous one's. See fetchStatus.
	prior := r.newestDeploymentID(ctx, id)
	if err := r.client.DeployApplication(ctx, id); err != nil {
		return err
	}
	return r.waiter.Wait(ctx, timeout, r.fetchStatus(id, prior))
}

func (r *applicationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, cfg resourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	// The config, not the plan, carries the write-only preview build
	// secret: the framework nulls it in the plan (tfutil.WriteOnlyCompanions).
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	inUse := previewSecretInUse(ctx, cfg, &resp.Diagnostics)
	resp.Diagnostics.Append(tfutil.SetWriteOnlyFlags(ctx, resp.Private, []string{previewSecretName}, inUse)...)
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := r.client.CreateApplication(ctx, client.CreateApplicationRequest{
		Name: plan.Name.ValueString(),
		// AppName seeds the server's generator, which appends its own suffix,
		// so the stored app name reads "<prefix>-<suffix>" like one made in
		// the UI. plan.AppName is never set in config (tfutil.ServerGeneratedAppName).
		AppName:       tfutil.AppNameSeed(plan.AppNamePrefix, plan.Name),
		Description:   plan.Description.ValueStringPointer(),
		EnvironmentID: plan.EnvironmentID.ValueString(),
		ServerID:      plan.ServerID.ValueStringPointer(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Creating application", err.Error())
		return
	}
	plan.ID = types.StringValue(created.ApplicationID)

	// application.create accepts only name/appName/description/environmentId/
	// serverId, so every operational setting has to go through a follow-up
	// application.update. Without this, replicas/auto_deploy/limits/command/
	// args set in configuration are silently ignored on the FIRST apply and
	// only take effect on a later one — caught by
	// TestAccApplication_operationalAttributes step 1.
	if req, d := updateRequest(ctx, created.ApplicationID, plan, cfg); !d.HasError() {
		if err := r.client.UpdateApplication(ctx, req); err != nil {
			r.persistPartial(ctx, resp, plan, "applying operational settings", err)
			return
		}
	} else {
		resp.Diagnostics.Append(d...)
		return
	}

	if step, err := r.saveSource(ctx, created.ApplicationID, plan); err != nil {
		r.persistPartial(ctx, resp, plan, step, err)
		return
	}
	if err := r.saveBuild(ctx, created.ApplicationID, plan); err != nil {
		r.persistPartial(ctx, resp, plan, "saving build settings", err)
		return
	}
	if !plan.Env.IsNull() || !plan.BuildArgs.IsNull() || !plan.BuildSecrets.IsNull() || !plan.CreateEnvFile.IsNull() {
		err := r.client.SaveApplicationEnvironment(ctx, environmentRequest(created.ApplicationID, plan))
		if err != nil {
			r.persistPartial(ctx, resp, plan, "saving environment variables", err)
			return
		}
	}
	current, err := r.client.GetApplication(ctx, created.ApplicationID)
	if err != nil {
		r.persistPartial(ctx, resp, plan, "reading the application back", err)
		return
	}
	resp.Diagnostics.Append(setComputed(ctx, current, &plan)...)
	plan.AssignedTo = tfutil.ApplyAssignment(ctx, &resp.Diagnostics, r.client, plan.AssignedTo, types.StringNull(),
		current.AssignedTo, tfutil.ServiceTarget("application", created.ApplicationID))

	if plan.DeployOnChange.ValueBool() {
		if err := r.deployAndWait(ctx, &plan); err != nil {
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			resp.Diagnostics.AddError("Deploying application", err.Error())
			return
		}
		if current, err = r.client.GetApplication(ctx, plan.ID.ValueString()); err == nil {
			resp.Diagnostics.Append(setComputed(ctx, current, &plan)...)
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *applicationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state resourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	inUse, flagDiags := tfutil.WriteOnlyFlags(ctx, req.Private, []string{previewSecretName})
	resp.Diagnostics.Append(flagDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	app, err := r.client.GetApplication(ctx, state.ID.ValueString())
	if errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddWarning("Application not found",
			fmt.Sprintf("application %s no longer exists; removing it from state", state.ID.ValueString()))
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading application", err.Error())
		return
	}
	resp.Diagnostics.Append(flatten(ctx, app, &state)...)
	hideWriteOnly(ctx, &state, inUse, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *applicationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state, cfg resourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	inUse := previewSecretInUse(ctx, cfg, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	plan.ID = state.ID
	if !tfutil.MoveIfChanged(ctx, &resp.Diagnostics, r.client, "application", id, plan.EnvironmentID, state.EnvironmentID) {
		return
	}

	// application.update carries name, description and every operational
	// setting. It is dialect B, so a field left out of the body keeps its
	// stored value silently — updateRequest therefore sends all of them from
	// the model on every call, and this guard only decides WHETHER to call.
	if !plan.Name.Equal(state.Name) || !plan.Description.Equal(state.Description) ||
		operationalChanged(plan, state) {
		req, d := updateRequest(ctx, id, plan, cfg)
		resp.Diagnostics.Append(d...)
		if isolatedVolumesRemoved(ctx, plan.PreviewDeployments, state.PreviewDeployments, &resp.Diagnostics) {
			isolated := true
			req.PreviewIsolatedVolumes = &isolated
		}
		if resp.Diagnostics.HasError() {
			return
		}
		if err := r.client.UpdateApplication(ctx, req); err != nil {
			resp.Diagnostics.AddError("Updating application", err.Error())
			return
		}
	}
	resp.Diagnostics.Append(tfutil.SetWriteOnlyFlags(ctx, resp.Private, []string{previewSecretName}, inUse)...)
	// watch_paths and enable_submodules live on the application row, not
	// inside a source block, but they are only writable through the source
	// save* endpoints. Leaving them out of this guard makes a change to
	// either one update Terraform state and never call the server — state
	// then claims a value the server does not hold, and because Read
	// faithfully reports the server's, the next refresh flips it back.
	// Caught by TestAccApplication_previouslyBlindFields step 2.
	sourceChanged := !plan.Github.Equal(state.Github) ||
		!plan.Git.Equal(state.Git) ||
		!plan.Docker.Equal(state.Docker) ||
		!plan.Gitlab.Equal(state.Gitlab) ||
		!plan.Bitbucket.Equal(state.Bitbucket) ||
		!plan.Gitea.Equal(state.Gitea) ||
		!plan.AzureDevops.Equal(state.AzureDevops) ||
		!plan.WatchPaths.Equal(state.WatchPaths) ||
		!plan.EnableSubmodules.Equal(state.EnableSubmodules)
	if sourceChanged {
		if step, err := r.saveSource(ctx, id, plan); err != nil {
			resp.Diagnostics.AddError("Updating application source", fmt.Sprintf("%s: %s", step, err))
			return
		}
	}
	if !plan.Build.Equal(state.Build) && !plan.Build.IsUnknown() {
		if err := r.saveBuild(ctx, id, plan); err != nil {
			resp.Diagnostics.AddError("Saving build settings", err.Error())
			return
		}
	}
	if !plan.Env.Equal(state.Env) || !plan.BuildArgs.Equal(state.BuildArgs) ||
		!plan.BuildSecrets.Equal(state.BuildSecrets) || !plan.CreateEnvFile.Equal(state.CreateEnvFile) {
		err := r.client.SaveApplicationEnvironment(ctx, environmentRequest(id, plan))
		if err != nil {
			resp.Diagnostics.AddError("Saving environment variables", err.Error())
			return
		}
	}
	current, err := r.client.GetApplication(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Reading application after update", err.Error())
		return
	}
	resp.Diagnostics.Append(setComputed(ctx, current, &plan)...)
	plan.AssignedTo = tfutil.ApplyAssignment(ctx, &resp.Diagnostics, r.client, plan.AssignedTo, state.AssignedTo,
		current.AssignedTo, tfutil.ServiceTarget("application", id))

	if plan.DeployOnChange.ValueBool() && deployNeeded(plan, state) {
		if err := r.deployAndWait(ctx, &plan); err != nil {
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			resp.Diagnostics.AddError("Deploying application", err.Error())
			return
		}
		if current, err = r.client.GetApplication(ctx, id); err == nil {
			resp.Diagnostics.Append(setComputed(ctx, current, &plan)...)
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *applicationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state resourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteApplication(ctx, state.ID.ValueString())
	if err != nil && !errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddError("Deleting application", err.Error())
	}
}

func (r *applicationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
	// deploy_on_change / deployment_timeout are provider-only: there is
	// nothing server-side to read them back from, so they must be seeded with
	// their schema defaults or the plan after an import is never empty. See
	// tfutil.ImportDeployDefaults for why the framework re-applies defaults on
	// every plan, not just on create.
	resp.Diagnostics.Append(tfutil.ImportDeployDefaults(ctx, &resp.State)...)
}
