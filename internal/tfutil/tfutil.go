// Package tfutil holds small schema helpers shared by service resources.
//
// TRAP: adding an Optional+Computed *nested* attribute (SingleNestedAttribute
// / ListNestedAttribute) to a resource will, on its own, produce a resource
// that never converges — every plan shows "(known after apply)" on unrelated
// computed attributes forever. The cause is not in this package: when config
// omits a nested-type attribute, Terraform core's objchange proposes null for
// it rather than carrying the prior object forward, so the proposed state
// differs from prior state, which opens the framework's gate on
// MarkComputedNilsAsUnknown (terraform-plugin-framework
// internal/fwserver/server_planresourcechange.go) — and that pass then marks
// EVERY Computed attribute whose *config* value is null as unknown, sweeping
// up id/created_at/app_name/status as collateral. The worked-through
// diagnosis and the working countermeasure live on the `build` attribute in
// internal/resources/application/resource.go (~lines 115-129); read that
// before adding such an attribute. Deliberately NOT generalised into a helper
// here — see the wave-1 notes.
package tfutil

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
)

// Schema defaults for the deploy-engine attributes (spec §5.5). These are
// referenced by DeployAttributes, ParseTimeout and ImportDeployDefaults so
// the three can never drift apart.
const (
	DefaultDeployOnChange    = true
	DefaultDeploymentTimeout = "15m"
)

// SignInRequirementDescription describes the sign-in requirement of an
// organization on the organization resource and data source.
const SignInRequirementDescription = "Sign-in method that the organization requires of its members: `none`, " +
	"`two_factor`, or `passkey`. Set it with `dokploy_organization_sign_in_requirement`. Dokploy v0.31.11 " +
	"added this attribute."

// DeployAttributes returns the deploy-engine attributes every service
// resource carries (spec §5.5): deploy_on_change default true,
// deployment_timeout default "15m".
func DeployAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"deploy_on_change": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Default:     booldefault.StaticBool(DefaultDeployOnChange),
			Description: "Deploy after a create, and after a change to an attribute that starts a deploy. Defaults to `true`.",
		},
		"deployment_timeout": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(DefaultDeploymentTimeout),
			Validators:  []validator.String{DurationString()},
			Description: "The maximum wait for a deploy to reach a terminal status, as a Go duration string. Defaults to `\"15m\"`. On timeout, the apply fails, but the deploy continues on the server.",
		},
	}
}

// ImportDeployDefaults seeds the deploy-engine attributes with their schema
// defaults in freshly imported state.
//
// Without this, `terraform import` can never produce a clean follow-up plan.
// The framework applies an attribute's Default on EVERY non-destroy plan
// whose *config* value is null, not only on create
// (terraform-plugin-framework internal/fwserver/server_planresourcechange.go,
// the AttributeDefault pass). deploy_on_change and deployment_timeout are
// provider-only — nothing server-side to import them from — so passthrough
// import leaves them null in state. A config that omits them (the normal
// case, since they have defaults) then plans `true` / `"15m"` against a null
// prior value, and the import is followed by a permanent non-empty plan.
// Writing the defaults at import time makes prior state equal the planned
// value, so the plan is empty.
func ImportDeployDefaults(ctx context.Context, state *tfsdk.State) diag.Diagnostics {
	var diags diag.Diagnostics
	diags.Append(state.SetAttribute(ctx, path.Root("deploy_on_change"), DefaultDeployOnChange)...)
	diags.Append(state.SetAttribute(ctx, path.Root("deployment_timeout"), DefaultDeploymentTimeout)...)
	return diags
}

// OnlyProviderAttributesChanged reports whether an update changes nothing
// but the named provider-only attributes. Dokploy stores no value for them,
// so such an update needs no API call and no deploy. A planned value that is
// unknown while the configuration leaves it null is a computed value, not a
// change. Any other difference returns false, and the caller then does its
// normal update.
func OnlyProviderAttributesChanged(req resource.UpdateRequest, names ...string) (bool, error) {
	var plan, state, config map[string]tftypes.Value
	if err := req.Plan.Raw.As(&plan); err != nil {
		return false, err
	}
	if err := req.State.Raw.As(&state); err != nil {
		return false, err
	}
	if err := req.Config.Raw.As(&config); err != nil {
		return false, err
	}
	for name, planned := range plan {
		if slices.Contains(names, name) || (!planned.IsKnown() && config[name].IsNull()) {
			continue
		}
		if !planned.Equal(state[name]) {
			return false, nil
		}
	}
	return true, nil
}

// UpdateNeedsDeploy reports whether an update of a service changes an
// attribute that the container sees. The others stay on the Dokploy record.
// environment_id needs a deploy: the env of a service can refer to the
// variables of its environment.
func UpdateNeedsDeploy(diags *diag.Diagnostics, req resource.UpdateRequest) bool {
	recordOnly, err := OnlyProviderAttributesChanged(req, "deploy_on_change", "deployment_timeout", "fresh_volumes", "delete_volumes",
		"name", "description", "icon", "assigned_to")
	if err != nil {
		diags.AddError("Comparing the plan with the state", err.Error())
	}
	return err == nil && !recordOnly
}

// ClientFromProviderData converts a provider's ProviderData into a
// *client.Client. It returns a nil client with no diagnostics when
// providerData is nil, which the framework does on the first Configure pass
// before the provider itself has been configured — callers must treat that as
// "nothing to do yet", not an error.
//
// Extracted because all six resources and data sources had a byte-identical
// copy of this. Lives in tfutil rather than a resource package so it can be
// shared without an import cycle (tfutil imports client; the resource and
// data-source packages import tfutil, never the reverse).
// StringOrNull maps a server-side optional string onto a Terraform value,
// treating BOTH JSON null and the empty string as "unset".
//
// Dokploy represents an unset optional string inconsistently even within one
// record: a field that was never set reads back as JSON null, while a field
// that was set and then cleared reads back as a literal "". Terraform config
// that omits the attribute holds null in either case, so a Read that
// reported "" produces a permanent `"" -> null` diff and the resource never
// converges.
//
// This is not hypothetical. internal/resources/environment established the
// rule for `env` in wave 2, but the siblings kept using
// types.StringPointerValue, which preserves "". The gap was invisible on the
// acceptance rig -- records created through the API get null, never "" --
// and only surfaced when wave 3 ran the round-trip against a production
// instance whose project and applications had been created through the
// Dokploy UI, which stores "". It produced a four-resource diff that could
// not be applied away.
//
// Use this for every OPTIONAL string on a read path. Do not use it for a
// field where "" is a meaningful value distinct from unset; none of the
// current resources has one.
func StringOrNull(s *string) types.String {
	if s == nil || *s == "" {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// StringOrKept reads an attribute whose column Dokploy v0.32.0 dropped
// (migration 0222). An older server still returns the value, and that value
// wins. A v0.32.0 server accepts the key on a write and never returns it, so
// the prior value stays. A null there fails the apply with "Provider produced
// inconsistent result".
func StringOrKept(s *string, prior types.String) types.String {
	if v := StringOrNull(s); !v.IsNull() {
		return v
	}
	return prior
}

// StringSetOrNull maps a server string array onto a set attribute. Both nil
// (JSON null) and [] collapse to a NULL set. The v0.30.0 network endpoints
// store a literal null on an explicit clear. `[]` is only the
// fresh-create shape. A clear never produces it. The attributes are
// Optional with no default, so an empty set in state would diff against
// config's null forever. A schema validator (SizeAtLeast(1)) keeps
// config from expressing [], so the collapse loses nothing.
func StringSetOrNull(ctx context.Context, items []string, diags *diag.Diagnostics) types.Set {
	if len(items) == 0 {
		return types.SetNull(types.StringType)
	}
	set, d := types.SetValueFrom(ctx, types.StringType, items)
	diags.Append(d...)
	return set
}

// StringSetRequest is the inverse: a null or unknown set means "unset",
// which the dialect B update endpoints expect as an explicit JSON null.
func StringSetRequest(ctx context.Context, set types.Set, diags *diag.Diagnostics) *[]string {
	if set.IsNull() || set.IsUnknown() {
		return nil
	}
	var items []string
	diags.Append(set.ElementsAs(ctx, &items, false)...)
	return &items
}

// SetStrings returns the known strings of a set in sorted order, or nil for
// a null or unknown set. It needs no diagnostics, so a request builder that
// returns only the request can use it.
func SetStrings(set types.Set) []string {
	if set.IsNull() || set.IsUnknown() {
		return nil
	}
	items := make([]string, 0, len(set.Elements()))
	for _, v := range set.Elements() {
		if s, ok := v.(types.String); ok && !s.IsNull() && !s.IsUnknown() {
			items = append(items, s.ValueString())
		}
	}
	slices.Sort(items)
	return items
}

// StringListOrNull is StringSetOrNull for an ordered list attribute (the
// `args` of a database engine): nil and [] both collapse to a NULL list.
// The attribute is Optional with no default and a SizeAtLeast(1)
// validator, so config can never express [] and the collapse loses nothing.
func StringListOrNull(ctx context.Context, items []string, diags *diag.Diagnostics) types.List {
	if len(items) == 0 {
		return types.ListNull(types.StringType)
	}
	list, d := types.ListValueFrom(ctx, types.StringType, items)
	diags.Append(d...)
	return list
}

// StringListRequest is StringSetRequest for a list attribute: a null or
// unknown list means "unset", sent as an explicit JSON null.
func StringListRequest(ctx context.Context, list types.List, diags *diag.Diagnostics) *[]string {
	if list.IsNull() || list.IsUnknown() {
		return nil
	}
	var items []string
	diags.Append(list.ElementsAs(ctx, &items, false)...)
	return &items
}

func ClientFromProviderData(providerData any) (*client.Client, diag.Diagnostics) {
	var diags diag.Diagnostics
	if providerData == nil {
		return nil, diags
	}
	c, ok := providerData.(*client.Client)
	if !ok {
		diags.AddError("Unexpected provider data", fmt.Sprintf("expected *client.Client, got %T", providerData))
		return nil, diags
	}
	return c, diags
}

// ParseTimeout parses deployment_timeout, defaulting to
// DefaultDeploymentTimeout on null/unknown.
func ParseTimeout(v types.String) (time.Duration, error) {
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return time.ParseDuration(DefaultDeploymentTimeout)
	}
	return time.ParseDuration(v.ValueString())
}

type durationString struct{}

func DurationString() validator.String { return durationString{} }

func (durationString) Description(context.Context) string {
	return "a Go duration string such as \"15m\" or \"1h30m\""
}

func (d durationString) MarkdownDescription(ctx context.Context) string {
	return d.Description(ctx)
}

func (durationString) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := time.ParseDuration(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid duration", err.Error())
	}
}

// ServerGeneratedAppName validates an `app_name` attribute that only Dokploy
// can set. On create, Dokploy appends a random six-character suffix to any
// appName it receives (buildAppName in packages/server/src/db/schema/utils.ts,
// v0.30.5), and compose.update and application.update drop appName from the
// request. A configured value therefore never equals the stored one, and
// Terraform fails the apply with "Provider produced inconsistent result after
// apply" (issue #39). The validator turns that into a plan-time error that
// says why.
func ServerGeneratedAppName() validator.String { return serverGeneratedAppName{} }

type serverGeneratedAppName struct{}

func (serverGeneratedAppName) Description(context.Context) string {
	return "must stay unset: Dokploy generates the app name"
}

func (v serverGeneratedAppName) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (serverGeneratedAppName) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Dokploy generates app_name",
		"Dokploy derives app_name from app_name_prefix (default: name) and appends a random suffix on create, and it ignores app_name on update. "+
			"A value that you set can never match the stored value, so the apply would fail. "+
			"Remove app_name from the configuration, set app_name_prefix to choose the part before the suffix, "+
			"and read the generated value from the state.")
}

var (
	appNamePrefixPattern = regexp.MustCompile(`^[a-z0-9._-]+$`)
	appNameSuffix        = regexp.MustCompile(`-[a-z0-9]{6}$`)
)

// AppNamePrefixValidators bound an `app_name_prefix` attribute to the values
// that Dokploy stores unchanged. The server accepts ^[a-zA-Z0-9._-]+$ up to 63
// characters (APP_NAME_REGEX in the same utils.ts), then cleanAppName
// lowercases the seed and buildAppName appends "-<six characters>". Lowercase
// only keeps the configured value equal to the derived one (AppNamePrefix);
// 56 keeps the whole app name inside the 63-character DNS label that a Docker
// service name needs.
func AppNamePrefixValidators() []validator.String {
	return []validator.String{
		stringvalidator.RegexMatches(appNamePrefixPattern, "must use only lowercase letters, digits, dots, underscores, and hyphens"),
		stringvalidator.LengthBetween(1, 56),
	}
}

// AppNameAttribute is the `app_name` attribute that compose, application, and
// the database engines share: Optional+Computed so a v1.0 state loads, with
// ServerGeneratedAppName so a configured value fails at plan time. libsql
// keeps its own Computed-only shape.
func AppNameAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Optional:      true,
		Computed:      true,
		Description:   "Internal Dokploy app name, `<app_name_prefix>-<suffix>`. The server generates it at create. You cannot set it; set `app_name_prefix` instead.",
		Validators:    []validator.String{ServerGeneratedAppName()},
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace(), stringplanmodifier.UseStateForUnknown()},
	}
}

// AppNamePrefixAttribute is the `app_name_prefix` attribute on every resource
// that seeds appName at create (AppNameSeed).
func AppNamePrefixAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Optional:      true,
		Computed:      true,
		Description:   "Prefix of the Dokploy app name. Dokploy appends `-<suffix>` (six random lowercase characters) at create and never changes the app name afterwards. Defaults to `name`. Use lowercase letters, digits, dots, underscores, and hyphens; 56 characters at most. A change replaces the resource. After an import the provider derives the value from `app_name`.",
		Validators:    AppNamePrefixValidators(),
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace(), stringplanmodifier.UseStateForUnknown()},
	}
}

// RefreshTokenDescription describes the deploy webhook token of a service
// whose webhook URL is `<endpoint>/api/<webhookPath>/<refresh_token>`. The
// resources and the data sources share it.
func RefreshTokenDescription(webhookPath string) string {
	return fmt.Sprintf("Token of the deploy webhook. Dokploy generates it at create. The webhook URL is `<endpoint>/api/%s/<refresh_token>`. Dokploy accepts a call only when auto deploy is on. A rotation in the Dokploy UI shows on the next refresh.", webhookPath)
}

// RefreshTokenAttribute is the read-only refresh_token of a resource. The
// token stays the same until a rotation, so the plan keeps the prior value.
func RefreshTokenAttribute(webhookPath string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed:      true,
		Sensitive:     true,
		Description:   RefreshTokenDescription(webhookPath),
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

// backupCustomNamePattern is the customName regex of backup.create and
// backup.update (Dokploy v0.31.0), without the empty alternative.
var backupCustomNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

// RemovedInDokployV032 is the deprecation message of each attribute whose
// column Dokploy v0.32.0 dropped.
const RemovedInDokployV032 = "Dokploy v0.32.0 removed this field, so the attribute has no effect on v0.32.0 or later. " +
	"The next major release of the provider removes the attribute."

// CronDescription describes a cron attribute. Dokploy checks the expression on
// every write since v0.32.0 (HTTP 400 "Invalid cron expression").
func CronDescription(example string) string {
	return "Cron expression with 5 or 6 fields, for example `" + example + "`, or an alias such as `@daily`. " +
		"Dokploy v0.32.0 or later rejects an invalid expression. An older version stores it, and the job never runs."
}

// BackupCronAttribute is the cron_expression of a backup. A backup, unlike a
// schedule, has no time zone field.
func BackupCronAttribute(example string) schema.StringAttribute {
	return schema.StringAttribute{
		Required:    true,
		Description: CronDescription(example) + " Dokploy uses the time zone of its own server process, which is UTC by default.",
	}
}

// BackupEnabledAttribute is the enabled flag of a backup. Dokploy leaves the
// field null for a record from the API alone, and such a backup never runs.
func BackupEnabledAttribute() schema.BoolAttribute {
	return schema.BoolAttribute{
		Optional: true, Computed: true, Default: booldefault.StaticBool(true),
		Description: "Whether the backup runs on its schedule. Defaults to `true`.",
	}
}

// ServerStringAttribute is a string that Dokploy sets on create and never
// changes, such as an id or a creation timestamp.
func ServerStringAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

// BackupCustomNameAttribute builds custom_name of dokploy_backup and
// dokploy_web_server_backup. The API rejects null, so the resource sends ""
// for a null value, and a read maps "" back to null.
func BackupCustomNameAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Optional: true,
		Description: "Name part of each backup file, before the timestamp: `<custom_name>-<timestamp>-<id>.sql.gz` for a " +
			"database (`.bson.gz` for MongoDB) and `webserver-backup-<custom_name>-<timestamp>.zip` for the Dokploy host. It starts with a letter or a digit, and it has only letters, digits, `.`, `_`, and `-`, at most 100 " +
			"characters. Omit it for file names without a custom part. Dokploy v0.31.0 added this attribute.",
		Validators: []validator.String{
			stringvalidator.LengthAtMost(100),
			stringvalidator.RegexMatches(backupCustomNamePattern,
				"must start with a letter or a digit and use only letters, digits, '.', '_', and '-'"),
		},
	}
}

// SharedWithOrganizationAttribute is the `shared_with_organization`
// attribute of the GitLab, Bitbucket, and Gitea providers. The flag has its
// own endpoint (gitProvider.toggleShare), so it follows builds_concurrency
// on dokploy_server: Optional+Computed without a default, and an omitted
// value keeps the server value. A provider shared in the Dokploy UI before
// the attribute existed therefore plans no change.
func SharedWithOrganizationAttribute() schema.BoolAttribute {
	return schema.BoolAttribute{
		Optional: true,
		Computed: true,
		Description: "Share the provider with every member of the organization. Dokploy sets `false` on a new " +
			"provider, which only its owner can use. If you omit the attribute, the provider keeps the server value.",
		PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
	}
}

// GitProviderAttributes returns the attributes that every git provider
// resource shares: shared_with_organization, id, git_provider_id and
// created_at. idKey is the API name of the type-specific id (giteaId),
// block the source block that references it (gitea), and label the
// display name (Gitea).
func GitProviderAttributes(idKey, block, label string) map[string]schema.Attribute {
	computed := func(description string) schema.StringAttribute {
		return schema.StringAttribute{
			Computed:      true,
			Description:   description,
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		}
	}
	return map[string]schema.Attribute{
		"shared_with_organization": SharedWithOrganizationAttribute(),
		"id":                       computed("The `" + idKey + "`. The `" + block + "." + block + "_id` of an application or a compose references it."),
		"git_provider_id":          computed("Id of the generic git-provider record that owns this " + label + " record."),
		"created_at":               computed("Creation timestamp from the server."),
	}
}

// OAuthProviderDescription is the resource description of
// dokploy_gitlab_provider and dokploy_gitea_provider. Both store an OAuth
// application that a person must authorize in a browser.
func OAuthProviderDescription(label, block, app, secret string) string {
	return "A " + label + " connection (Settings > Git): the " + app + " that lets Dokploy list and clone " +
		"repositories. Applications and composes then use the `" + block + "` source block with this record's `id`.\n\n" +
		"~> **A person must authorize the application once in a browser.** Terraform stores the " + app + " " +
		"credentials. Until someone opens Settings > Git in the Dokploy UI and completes the authorization, Dokploy " +
		"holds no access token, the `dokploy_" + block + "_provider` data source reports `is_configured = false`, and a " +
		"deploy from this provider fails.\n\n" +
		"~> **Dokploy stores and returns `" + secret + "` in cleartext.** The attribute is sensitive, so Terraform does not " +
		"print it. The user who created the connection, and each owner or admin of the organization, can read it " +
		"through the API. The `" + secret + "_wo` companion keeps it out of the Terraform state."
}

// ForgeSourceBlock returns the optional source block of a git provider on an
// application or a compose: `<block>_id`, repository and branch, plus attrs,
// which can replace them. label is the display name (Gitea).
func ForgeSourceBlock(block, label, description string, attrs map[string]schema.Attribute) schema.SingleNestedAttribute {
	all := map[string]schema.Attribute{
		block + "_id": schema.StringAttribute{
			Required:    true,
			Description: "Id of the " + label + " provider in Dokploy: `dokploy_" + block + "_provider.id` or the data source's `id`.",
		},
		"repository": schema.StringAttribute{Required: true, Description: "Repository name."},
		"branch":     schema.StringAttribute{Required: true, Description: "Branch to deploy."},
	}
	for k, v := range attrs {
		all[k] = v
	}
	return schema.SingleNestedAttribute{Optional: true, Description: description, Attributes: all}
}

// BuildPathAttribute is the build_path of an application source block.
func BuildPathAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Optional: true, Computed: true, Default: stringdefault.StaticString("/"),
		Description: "Path inside the repository to build from. Defaults to `/`.",
	}
}

// TriggerTagsAttribute is the trigger_tags of a GitHub source. The server
// trims each pattern and rejects an empty one, so the validator refuses a
// value that could not round-trip.
func TriggerTagsAttribute() schema.ListAttribute {
	return schema.ListAttribute{
		Optional:    true,
		ElementType: types.StringType,
		Description: "Glob patterns for the tag names that start an auto-deploy, for example `v*`. A pattern that starts with `!` " +
			"excludes the tags that it matches. Dokploy uses the patterns only for a GitHub source with `trigger_type = \"tag\"`. " +
			"Omit it to deploy on every tag. The tag only starts the deploy: Dokploy builds the newest commit of the branch, not the commit of the tag. " +
			"The attribute needs Dokploy v0.32.1 or later.",
		Validators: []validator.List{
			listvalidator.SizeAtLeast(1),
			listvalidator.ValueStringsAre(stringvalidator.RegexMatches(
				regexp.MustCompile(`^\S(.*\S)?$`), "must not be empty, and must not start or end with a space")),
		},
	}
}

// AssignedToDescription describes the `assigned_to` attribute. The
// resources and the data sources share it.
const AssignedToDescription = "ID of the Dokploy user that the item is assigned to. Dokploy assigns a new item to the " +
	"user of the API key. An item from before Dokploy v0.31.9 has no assignee. Dokploy v0.31.9 added this attribute."

// AssignedToAttribute is the `assigned_to` attribute of a project, an
// environment, and every service (Dokploy v0.31.9). Dokploy sets the
// creator at create, so the attribute is Optional+Computed without a
// default. The create and update endpoints do not accept the field: only
// the admin endpoint project.reassign changes it. Dokploy has no call that
// clears an assignment, so an omitted value keeps the server value.
func AssignedToAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Optional: true,
		Computed: true,
		Description: AssignedToDescription + " Set it to assign the item to another member of the organization. " +
			"The provider then calls `project.reassign`, so the API key must belong to an owner or an admin. " +
			"If the new assignee has the member role, Dokploy also gives that member access to the item. " +
			"If you omit the attribute, the item keeps its server value.",
		Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

// Reassigner calls project.reassign. *client.Client implements it; the
// database engines pass their Kind client.
type Reassigner interface {
	Reassign(ctx context.Context, req client.ReassignRequest) error
}

// ApplyAssignment returns the assigned_to value for the state after a
// create or an update, and calls project.reassign when necessary.
//
//   - planned is the plan value, and prior is the prior state value
//     (types.StringNull() on a create).
//   - current is the server value that the create or the update read back.
//   - target names the item; ApplyAssignment sets its UserID.
//
// An unknown plan value (a create without the attribute) takes current.
// A plan value equal to prior takes the plan value without a call: a
// change on the server in the same apply, such as a project reassignment
// that moves its children, shows on the next refresh. In every other case
// the endpoint is called when current differs from the plan value. A failed
// call adds an error to diags and returns current, because the item exists
// on the server.
func ApplyAssignment(ctx context.Context, diags *diag.Diagnostics, c Reassigner, planned, prior types.String, current *string, target client.ReassignRequest) types.String {
	if planned.IsUnknown() {
		return StringOrNull(current)
	}
	if planned.Equal(prior) || planned.IsNull() {
		return planned
	}
	if current != nil && *current == planned.ValueString() {
		return planned
	}
	target.UserID = planned.ValueString()
	if err := c.Reassign(ctx, target); err != nil {
		diags.AddError("Error assigning the item to user "+target.UserID, err.Error())
		return StringOrNull(current)
	}
	return planned
}

// ServiceTarget is the ReassignRequest of one service. serviceType is the
// Dokploy service type, such as "application" or "postgres".
func ServiceTarget(serviceType, id string) client.ReassignRequest {
	return client.ReassignRequest{Services: []client.ReassignService{{ID: id, Type: serviceType}}}
}

// ApplyShare calls gitProvider.toggleShare when want is known and differs
// from the flag of gp, the record that the server returned, and then sets
// that flag, so a flatten of the record reads the new value. A failed call
// adds an error to diags; the caller still sets the state, because the
// record exists on the server.
func ApplyShare(ctx context.Context, diags *diag.Diagnostics, c *client.Client, gp *client.GitProvider, want types.Bool) {
	if want.IsNull() || want.IsUnknown() || want.ValueBool() == gp.SharedWithOrganization {
		return
	}
	err := c.ToggleGitProviderShare(ctx, client.ToggleGitProviderShareRequest{
		GitProviderID:          gp.GitProviderID,
		SharedWithOrganization: want.ValueBool(),
	})
	if err != nil {
		diags.AddError("Sharing the git provider", err.Error())
		return
	}
	gp.SharedWithOrganization = want.ValueBool()
}

// EnvironmentMoveNote ends the environment_id description of the application
// and database resources. A change calls <router>.move (MoveService), which
// keeps the container and its data. The compose and libsql resources deploy
// after a move, so they have their own text.
const EnvironmentMoveNote = "A change moves the service to the new environment in place, with its container and data. " +
	"The move does not deploy: references to environment variables resolve at the next deploy."

// MoveIfChanged moves a service when the planned environment differs from
// the state. Update calls it before its other writes.
func MoveIfChanged(ctx context.Context, diags *diag.Diagnostics, c *client.Client, router, id string, plan, state types.String) bool {
	if plan.Equal(state) {
		return true
	}
	if err := c.MoveService(ctx, router, id, plan.ValueString()); err != nil {
		diags.AddError("Moving the service to environment "+plan.ValueString(), err.Error())
		return false
	}
	return true
}

// AppNamePrefix returns the part of a stored app name before the suffix that
// buildAppName appended: one trailing "-" and six lowercase characters
// (generatePassword(6) in packages/server/src/templates/index.ts). A value
// without that tail comes back unchanged.
func AppNamePrefix(appName string) string {
	return appNameSuffix.ReplaceAllString(appName, "")
}

// AppNameSeed picks the value that seeds Dokploy's app-name generator at
// create: app_name_prefix when the plan has one, else name.
func AppNameSeed(prefix, name types.String) string {
	if prefix.IsNull() || prefix.IsUnknown() {
		return name.ValueString()
	}
	return prefix.ValueString()
}

// WriteOnlyOptions tunes WriteOnlyCompanions.
type WriteOnlyOptions struct {
	// ExactlyOne is true when the base attribute is Optional only because
	// the write-only form can replace it: the pair then needs exactly one
	// value. Otherwise the two only conflict.
	ExactlyOne bool
	// Nested is true when the base attribute sits inside a nested attribute;
	// the validators then reference it relative to the companion.
	Nested bool
	// SentOnEveryUpdate is true when the resource sends the write-only value
	// on every update, because the server never returns the secret and each
	// update carries the full body. The version then only starts an update
	// when nothing else changed.
	SentOnEveryUpdate bool
	// Replace is true when Dokploy cannot change the stored secret: a new
	// version then replaces the resource.
	Replace bool
	// Effect is an optional sentence for the effect of a version change,
	// for example "A version change starts a redeploy."
	Effect string
}

// WriteOnlyCompanions returns the two companions of the Sensitive attribute
// name: `<name>_wo`, the write-only form, and `<name>_wo_version`, the
// version that gates a new write-only value. The framework keeps a
// write-only value out of the plan and the state, so the version is the only
// signal that tells Update that the value changed (the HashiCorp convention,
// for example aws_db_instance.password_wo_version).
//
// A Terraform CLI before 1.11 rejects a non-null write-only value at
// validation with a message that names the version (the framework's own
// check). It accepts the schema, and a config that leaves the companions
// unset behaves as before.
func WriteOnlyCompanions(name string, o WriteOnlyOptions) map[string]schema.Attribute {
	wo := name + "_wo"
	version := wo + "_version"
	ref := func(attr string) path.Expression {
		if o.Nested {
			return path.MatchRelative().AtParent().AtName(attr)
		}
		return path.MatchRoot(attr)
	}
	pick := stringvalidator.ConflictsWith(ref(name))
	rule := "Do not set it together with `" + name + "`."
	if o.ExactlyOne {
		pick = stringvalidator.ExactlyOneOf(ref(name))
		rule = "Set exactly one of `" + name + "` and `" + wo + "`."
	}
	effect := ""
	if o.Effect != "" {
		effect = " " + o.Effect
	}
	woSuffix := " A new value reaches the server only when `" + version + "` changes."
	versionText := "Change it to send the current `" + wo + "` value to the server."
	if o.SentOnEveryUpdate {
		woSuffix = " The server does not return the value, so every update sends it. Change `" + version + "` to start an update when only this value changed."
		versionText = "Change it to start an update when only `" + wo + "` changed."
	}
	versionAttr := schema.Int64Attribute{
		Optional:    true,
		Description: "Version of `" + wo + "`. " + versionText + effect + " It needs `" + wo + "`.",
		Validators:  []validator.Int64{int64validator.AlsoRequires(ref(wo))},
	}
	if o.Replace {
		versionAttr.PlanModifiers = []planmodifier.Int64{int64planmodifier.RequiresReplace()}
	}
	return map[string]schema.Attribute{
		wo: schema.StringAttribute{
			Optional:  true,
			WriteOnly: true,
			Sensitive: true,
			Description: "Write-only form of `" + name + "`. Terraform keeps it out of the plan and the state. " +
				"It needs Terraform 1.11 or later. " + rule + woSuffix,
			Validators: []validator.String{pick},
		},
		version: versionAttr,
	}
}

// SecretToCreate returns the value that a Create call sends for a secret
// with write-only companions: the plain attribute when the plan has it, else
// the configured write-only value. Only the config carries a write-only
// value; the plan and the state hold null for it. "" means that neither is
// set, which a Computed secret leaves to the server.
func SecretToCreate(plain, wo types.String) string {
	if !plain.IsNull() && !plain.IsUnknown() {
		return plain.ValueString()
	}
	return wo.ValueString()
}

// SecretToUpdate returns the value that an Update call sends for a secret
// with write-only companions, and whether to send it at all. priorPlain is
// the plain attribute's prior state; version and priorVersion are the
// planned and the prior value of the version companion.
//   - the plain attribute is in the plan: send it.
//   - the config has no write-only value: send nothing. A Computed secret
//     then keeps the server's value, a plain one is left alone.
//   - the plain attribute just left the state (the config switched to the
//     companion), or the version changed: send the write-only value.
//   - otherwise: send nothing. The server keeps the value it holds.
func SecretToUpdate(plain, wo, priorPlain types.String, version, priorVersion types.Int64) (string, bool) {
	if !plain.IsNull() && !plain.IsUnknown() {
		return plain.ValueString(), true
	}
	if wo.IsNull() || wo.IsUnknown() {
		return "", false
	}
	if !priorPlain.IsNull() || !version.Equal(priorVersion) {
		return wo.ValueString(), true
	}
	return "", false
}

// ComputedSecretPlan returns the plan modifier of a Computed secret that has
// write-only companions. It replaces UseStateForUnknown, which copies a null
// prior state forward as a KNOWN null; Terraform then refuses an apply that
// fills the value in ("Provider produced inconsistent result after apply").
// The modifier keeps that behavior for a known prior value, and adds two
// cases for the companion:
//   - the config sets `<name>_wo`: the state will hold null, so the plan
//     says null now instead of "known after apply".
//   - the prior state holds null and the config sets neither: the plan stays
//     unknown, and the apply fills in the server's value. This is the
//     switch back from the companion to the server-generated value.
func ComputedSecretPlan(name string) planmodifier.String {
	return computedSecretPlan{wo: path.Root(name + "_wo")}
}

type computedSecretPlan struct{ wo path.Path }

func (computedSecretPlan) Description(ctx context.Context) string {
	return "Keeps the prior state value for an unknown plan value. The plan is null when the write-only companion is set, and stays unknown when the prior value is null."
}

func (m computedSecretPlan) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m computedSecretPlan) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	// Do nothing on create, for a known planned value, or for an unknown
	// configuration value (the three UseStateForUnknown guards).
	if req.State.Raw.IsNull() || !req.PlanValue.IsUnknown() || req.ConfigValue.IsUnknown() {
		return
	}
	var wo types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, m.wo, &wo)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !wo.IsNull() {
		resp.PlanValue = types.StringNull()
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// PrivateState is the part of the framework's resource private state that
// the write-only flag uses. The framework declares the concrete type in an
// internal package, so the Private field of every resource request and
// response satisfies this interface instead.
type PrivateState interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

func writeOnlyKey(name string) string { return "write_only:" + name }

// SetWriteOnlyFlag records in the private state whether the secret name came
// from its write-only companion. Read consults the flag with WriteOnlyFlag
// and then keeps the server's value out of the state. The Dokploy API
// returns every stored secret on a read, so without the flag a refresh would
// put the secret back into the state. A false flag removes the key.
func SetWriteOnlyFlag(ctx context.Context, p PrivateState, name string, on bool) diag.Diagnostics {
	if !on {
		return p.SetKey(ctx, writeOnlyKey(name), nil)
	}
	return p.SetKey(ctx, writeOnlyKey(name), []byte("true"))
}

// WriteOnlyFlag reports the flag that SetWriteOnlyFlag stored. A state from
// a release before the companions has no key and reads false, so the plain
// attribute keeps its refresh behavior.
func WriteOnlyFlag(ctx context.Context, p PrivateState, name string) (bool, diag.Diagnostics) {
	v, diags := p.GetKey(ctx, writeOnlyKey(name))
	return string(v) == "true", diags
}

// SetWriteOnlyFlags records one flag per secret in names, from inUse. An
// update calls it only after Dokploy accepted the write. The framework keeps
// the private state of a failed update, and with the flag the next refresh
// hides the old plain secret: no difference remains, so a move to the
// companion would be lost.
func SetWriteOnlyFlags(ctx context.Context, p PrivateState, names []string, inUse map[string]bool) diag.Diagnostics {
	var diags diag.Diagnostics
	for _, name := range names {
		diags.Append(SetWriteOnlyFlag(ctx, p, name, inUse[name])...)
	}
	return diags
}

// WriteOnlyFlags reads the flag of every secret in names.
func WriteOnlyFlags(ctx context.Context, p PrivateState, names []string) (map[string]bool, diag.Diagnostics) {
	var diags diag.Diagnostics
	inUse := make(map[string]bool, len(names))
	for _, name := range names {
		on, d := WriteOnlyFlag(ctx, p, name)
		diags.Append(d...)
		inUse[name] = on
	}
	return inUse, diags
}
