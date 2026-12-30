// Package schedule holds dokploy_schedule: a cron job Dokploy runs against
// a service, a remote server, or the Dokploy host itself.
package schedule

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
	"github.com/vanillauys/terraform-provider-dokploy/internal/tfutil"
)

var (
	_ resource.Resource                = (*scheduleResource)(nil)
	_ resource.ResourceWithConfigure   = (*scheduleResource)(nil)
	_ resource.ResourceWithImportState = (*scheduleResource)(nil)

	_ resource.ResourceWithValidateConfig = (*scheduleResource)(nil)
)

type scheduleResource struct{ client *client.Client }

func NewResource() resource.Resource { return &scheduleResource{} }

func (r *scheduleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_schedule"
}

func (r *scheduleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	requiresReplace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "A cron job that Dokploy runs on a service, a remote server, or the Dokploy host.\n\n" +
			"A job of type `server` or `dokploy-server` needs an API key of an owner or an admin of the organization.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Schedule id.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{Required: true, Description: "Display name."},
			"cron_expression": schema.StringAttribute{
				Required:    true,
				Description: tfutil.CronDescription("0 3 * * *"),
			},
			"command": schema.StringAttribute{
				Optional: true,
				Description: "Command that the job runs in the container of the service. Required for each target except `server` and " +
					"`dokploy-server`: Dokploy ignores it for these two, which need `script`.",
			},
			"schedule_type": schema.StringAttribute{
				Required: true,
				Description: "The target of the job: `application`, `compose`, `server`, `dokploy-server`, or a database: `postgres`, " +
					"`mysql`, `mariadb`, `mongo`, `redis`, or `libsql`. `dokploy-server` runs on the Dokploy host and takes no " +
					"`service_id`. Dokploy v0.32.1 added the database targets. A change forces a replacement.",
				PlanModifiers: requiresReplace,
				Validators:    []validator.String{stringvalidator.OneOf(client.ScheduleTypes...)},
			},
			"service_id": schema.StringAttribute{
				Optional: true,
				Description: "Id of the application, compose service, database, or server that the job runs on. Required for each " +
					"`schedule_type` except `dokploy-server`, which has no parent. A change forces a replacement.",
				PlanModifiers: requiresReplace,
			},
			"shell_type": schema.StringAttribute{
				Optional: true, Computed: true,
				Description: "Shell for the command: `bash` or `sh`. Defaults to `sh` for a database, because a small database " +
					"image has no `bash`, and to `bash` for each other target. Dokploy ignores it for `server` and `dokploy-server`, which always use `bash`.",
				PlanModifiers: []planmodifier.String{shellDefault{}},
				Validators:    []validator.String{stringvalidator.OneOf(client.ShellTypes...)},
			},
			"enabled": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				Description: "Whether the job runs. Defaults to `true`.",
			},
			"description": schema.StringAttribute{
				DeprecationMessage: tfutil.RemovedInDokployV032,
				Optional:           true,
				Description: "Free-form description. Dokploy v0.32.0 removed this field: on v0.32.0 or later the value " +
					"stays in the Terraform state only.",
			},
			"script": schema.StringAttribute{
				Optional:    true,
				Description: "Bash script that a `server` or `dokploy-server` job runs on the host. Required for these two, and Dokploy ignores it for each other target.",
			},
			"timezone": schema.StringAttribute{
				Optional: true,
				Description: "IANA timezone for the cron expression, for example `Africa/Johannesburg`. If you omit it, Dokploy uses " +
					"UTC. Dokploy v0.32.0 or later rejects an unknown timezone.",
			},
			"service_name": schema.StringAttribute{
				Optional:    true,
				Description: "Name of the service in the compose file whose container runs the command. Required for a `compose` job: without it, Dokploy finds no container.",
			},
			"app_name": schema.StringAttribute{
				Computed:      true,
				Description:   "Internal Dokploy app name. The server generates it.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_at": schema.StringAttribute{
				Computed:      true,
				Description:   "Creation timestamp from the server.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *scheduleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := tfutil.ClientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// shellDefault plans the shell_type that Dokploy picks for an absent
// shellType. It is a plan modifier because a schema Default cannot read
// schedule_type.
type shellDefault struct{}

func (shellDefault) Description(context.Context) string {
	return "Defaults to sh for a database and to bash for each other target."
}

func (m shellDefault) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (shellDefault) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}
	var scheduleType types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("schedule_type"), &scheduleType)...)
	switch {
	case scheduleType.IsUnknown():
		resp.PlanValue = types.StringUnknown()
	case slices.Contains(client.ScheduleDatabaseTypes, scheduleType.ValueString()):
		resp.PlanValue = types.StringValue("sh")
	default:
		resp.PlanValue = types.StringValue("bash")
	}
}

// ValidateConfig demands the attribute that the target runs: a job without it
// applies, and then does nothing or fails on each run.
func (r *scheduleResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg resourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || cfg.ScheduleType.IsUnknown() {
		return
	}
	scheduleType := cfg.ScheduleType.ValueString()
	need := func(name string, value types.String, reason string) {
		if !value.IsUnknown() && value.ValueString() == "" {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Invalid schedule configuration",
				fmt.Sprintf("`%s` is required when `schedule_type` is `%s`: %s.", name, scheduleType, reason))
		}
	}
	if scheduleType == "server" || scheduleType == "dokploy-server" {
		need("script", cfg.Script, "Dokploy runs the script on the host and ignores `command`")
		return
	}
	need("command", cfg.Command, "Dokploy runs the command in the container of the service")
	if scheduleType == "compose" {
		need("service_name", cfg.ServiceName, "Dokploy finds no container without it")
	}
}

// validateParent enforces that service_id is present for every schedule_type
// that has a parent, and absent for the one that does not.
//
// It runs in Create/Update rather than as a ConfigValidator because the rule
// is conditional on another attribute's value, which the stock config
// validators cannot express.
func validateParent(m resourceModel) error {
	hasID := !m.ServiceID.IsNull() && m.ServiceID.ValueString() != ""
	if m.ScheduleType.ValueString() == "dokploy-server" {
		if hasID {
			return fmt.Errorf(
				"`service_id` must not be set when `schedule_type` is `dokploy-server`: " +
					"that schedule runs against the Dokploy host itself and has no parent service")
		}
		return nil
	}
	if !hasID {
		return fmt.Errorf("`service_id` is required when `schedule_type` is %q",
			m.ScheduleType.ValueString())
	}
	return nil
}

func (r *scheduleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan resourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := validateParent(plan); err != nil {
		resp.Diagnostics.AddError("Invalid schedule configuration", err.Error())
		return
	}
	created, err := r.client.CreateSchedule(ctx, createRequest(plan))
	if err != nil {
		resp.Diagnostics.AddError("Creating schedule", err.Error())
		return
	}
	flatten(created, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *scheduleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state resourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, err := r.client.GetSchedule(ctx, state.ID.ValueString())
	if err != nil {
		if errors.Is(err, client.ErrNotFound) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Reading schedule", err.Error())
		return
	}
	flatten(s, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *scheduleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan resourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := validateParent(plan); err != nil {
		resp.Diagnostics.AddError("Invalid schedule configuration", err.Error())
		return
	}
	if err := r.client.UpdateSchedule(ctx, updateRequest(plan)); err != nil {
		resp.Diagnostics.AddError("Updating schedule", err.Error())
		return
	}
	s, err := r.client.GetSchedule(ctx, plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading schedule after update", err.Error())
		return
	}
	flatten(s, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *scheduleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state resourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteSchedule(ctx, state.ID.ValueString()); err != nil && !errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddError("Deleting schedule", err.Error())
	}
}

func (r *scheduleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
