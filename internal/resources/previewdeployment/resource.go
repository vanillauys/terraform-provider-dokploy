// Package previewdeployment holds dokploy_preview_deployment: a copy of an
// application that runs one branch or one image tag on its own domain.
package previewdeployment

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
	"github.com/vanillauys/terraform-provider-dokploy/internal/deploy"
	"github.com/vanillauys/terraform-provider-dokploy/internal/tfutil"
)

var (
	_ resource.Resource                     = (*previewResource)(nil)
	_ resource.ResourceWithConfigure        = (*previewResource)(nil)
	_ resource.ResourceWithImportState      = (*previewResource)(nil)
	_ resource.ResourceWithConfigValidators = (*previewResource)(nil)
)

type resourceModel struct {
	ID                types.String `tfsdk:"id"`
	ApplicationID     types.String `tfsdk:"application_id"`
	Branch            types.String `tfsdk:"branch"`
	Tag               types.String `tfsdk:"tag"`
	DeploymentTimeout types.String `tfsdk:"deployment_timeout"`
	AppName           types.String `tfsdk:"app_name"`
	URL               types.String `tfsdk:"url"`
	Status            types.String `tfsdk:"status"`
	CreatedAt         types.String `tfsdk:"created_at"`
}

type previewResource struct {
	client *client.Client
	waiter deploy.Waiter
}

func NewResource() resource.Resource { return &previewResource{} }

func (r *previewResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_preview_deployment"
}

func (r *previewResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "A preview of an application: a copy that runs one branch or one image tag on its own domain. The " +
			"`preview_deployments` block of `dokploy_application` holds the settings of its previews, such as the wildcard " +
			"domain, the port, and the environment variables. The block does not need `enabled = true`, which only controls " +
			"the previews of pull requests. Dokploy v0.32.0 added this resource.\n\n" +
			"The provider deploys the preview once, when it creates it. To deploy it again after a change to the application, " +
			"use `replace_triggered_by` or the Dokploy UI.\n\n" +
			"~> Each preview counts toward `preview_deployments.limit` of the application, which is `3` by default. The " +
			"previews of pull requests count too.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "Preview deployment id.", PlanModifiers: keep},
			"application_id": schema.StringAttribute{
				Required:      true,
				Description:   "Id of the application. A change replaces the preview.",
				PlanModifiers: replace,
			},
			"branch": schema.StringAttribute{
				Optional: true,
				Description: "Branch to deploy, for an application with a git source. Set exactly one of `branch` or `tag`. " +
					"A change replaces the preview.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: replace,
			},
			"tag": schema.StringAttribute{
				Optional: true,
				Description: "Image tag to deploy, for an application with a `docker` source. It replaces the tag of the " +
					"application image. Set exactly one of `branch` or `tag`. A change replaces the preview.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: replace,
			},
			"deployment_timeout": tfutil.DeployAttributes()["deployment_timeout"],
			"app_name": schema.StringAttribute{
				Computed:      true,
				Description:   "Name of the Docker service of the preview.",
				PlanModifiers: keep,
			},
			"url": schema.StringAttribute{
				Computed:      true,
				Description:   "Address of the preview, for example `https://preview-api-x1y2z3.example.com`.",
				PlanModifiers: keep,
			},
			"status": schema.StringAttribute{
				Computed:      true,
				Description:   "Status of the last deploy: `idle`, `running`, `done`, or `error`.",
				PlanModifiers: keep,
			},
			"created_at": schema.StringAttribute{
				Computed:      true,
				Description:   "Creation timestamp from the server.",
				PlanModifiers: keep,
			},
		},
	}
}

func (r *previewResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("branch"), path.MatchRoot("tag")),
	}
}

func (r *previewResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := tfutil.ClientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

func flatten(p *client.PreviewDeployment, m *resourceModel) {
	m.ID = types.StringValue(p.PreviewDeploymentID)
	m.ApplicationID = types.StringValue(p.ApplicationID)
	m.Branch = tfutil.StringOrNull(p.Branch)
	m.Tag = tfutil.StringOrNull(p.ImageTag)
	m.AppName = types.StringValue(p.AppName)
	m.Status = types.StringValue(p.PreviewStatus)
	m.CreatedAt = types.StringValue(p.CreatedAt)
	m.URL = types.StringNull()
	if p.Domain != nil {
		scheme := "http"
		if p.Domain.HTTPS {
			scheme = "https"
		}
		m.URL = types.StringValue(scheme + "://" + p.Domain.Host)
	}
}

// find returns the preview of the planned branch or tag, or nil. The preview
// of a pull request never matches, because the server keeps it apart.
func find(ps []client.PreviewDeployment, m resourceModel) *client.PreviewDeployment {
	for i, p := range ps {
		if p.PullRequestID == nil && tfutil.StringOrNull(p.Branch).Equal(m.Branch) && tfutil.StringOrNull(p.ImageTag).Equal(m.Tag) {
			return &ps[i]
		}
	}
	return nil
}

// fetchStatus builds the poll function for the deploy waiter. A new preview
// has no earlier deploy, so each terminal status belongs to this one.
func (r *previewResource) fetchStatus(id string) deploy.Fetch {
	return func(ctx context.Context) (deploy.Status, string, error) {
		p, err := r.client.GetPreviewDeployment(ctx, id)
		if err != nil {
			return "", "", err
		}
		status := deploy.Status(p.PreviewStatus)
		if status != deploy.StatusError {
			return status, "", nil
		}
		if ds, err := r.client.ListDeployments(ctx, "previewDeployment", id); err == nil && len(ds) > 0 {
			return status, ds[0].DeploymentID, nil
		}
		return status, "", nil
	}
}

func (r *previewResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan resourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, err := tfutil.ParseTimeout(plan.DeploymentTimeout)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("deployment_timeout"), "Invalid deployment_timeout", err.Error())
		return
	}
	// The create endpoint returns an existing preview, and a destroy would
	// then delete a preview that Terraform did not make.
	existing, err := r.client.ListPreviewDeployments(ctx, plan.ApplicationID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading the previews of the application", err.Error())
		return
	}
	if p := find(existing, plan); p != nil {
		resp.Diagnostics.AddError("The preview deployment already exists", fmt.Sprintf(
			"Application %s already has preview %s for this branch or tag. Import it, or delete it in Dokploy.",
			p.ApplicationID, p.PreviewDeploymentID))
		return
	}
	id, err := r.client.CreatePreviewDeployment(ctx, client.CreatePreviewDeploymentRequest{
		ApplicationID: plan.ApplicationID.ValueString(),
		Branch:        plan.Branch.ValueString(),
		Tag:           plan.Tag.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Creating preview deployment", err.Error())
		return
	}
	// Store the id first: a failed read or deploy then leaves a tainted
	// resource, and the next apply replaces it.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	deployErr := r.waiter.Wait(ctx, timeout, r.fetchStatus(id))
	if deployErr != nil {
		resp.Diagnostics.AddError("Deploying preview deployment", deployErr.Error())
	}
	p, err := r.client.GetPreviewDeployment(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Reading preview deployment", err.Error())
		return
	}
	flatten(p, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *previewResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state resourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := r.client.GetPreviewDeployment(ctx, state.ID.ValueString())
	if err != nil {
		if errors.Is(err, client.ErrNotFound) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Reading preview deployment", err.Error())
		return
	}
	flatten(p, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update runs only for deployment_timeout, which Dokploy does not store.
func (r *previewResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan resourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *previewResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state resourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeletePreviewDeployment(ctx, state.ID.ValueString()); err != nil && !errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddError("Deleting preview deployment", err.Error())
	}
}

func (r *previewResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("deployment_timeout"), tfutil.DefaultDeploymentTimeout)...)
}
