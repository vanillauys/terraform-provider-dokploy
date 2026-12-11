// Package signinrequirement holds dokploy_organization_sign_in_requirement:
// the sign-in method that the API key's active organization requires.
package signinrequirement

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
	"github.com/vanillauys/terraform-provider-dokploy/internal/tfutil"
)

var (
	_ resource.Resource                = (*signInRequirementResource)(nil)
	_ resource.ResourceWithConfigure   = (*signInRequirementResource)(nil)
	_ resource.ResourceWithImportState = (*signInRequirementResource)(nil)
)

// none is the Dokploy default, which Delete writes back.
const none = "none"

type signInRequirementResource struct{ client *client.Client }

func NewResource() resource.Resource { return &signInRequirementResource{} }

type resourceModel struct {
	ID          types.String `tfsdk:"id"`
	Requirement types.String `tfsdk:"requirement"`
}

func (r *signInRequirementResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_organization_sign_in_requirement"
}

func (r *signInRequirementResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The sign-in method that the API key's active organization requires of its members. A member " +
			"who does not meet it can only open the Dokploy page that sets up the method. API keys are exempt. " +
			"Dokploy v0.31.11 added this setting.\n\n" +
			"~> Dokploy changes the requirement of the active organization only, so declare this resource once for " +
			"each provider instance. The user of the API key must be the owner of the organization and must already " +
			"meet the requirement: `two_factor` needs two-factor authentication on that user. Dokploy accepts " +
			"`passkey` only from a session that started with a passkey, so an API key cannot set it. A " +
			"configuration can keep a `passkey` requirement that the owner set in the Dokploy UI. " +
			"`terraform destroy` sets the requirement back to `none`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Id of the active organization.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"requirement": schema.StringAttribute{
				Required:    true,
				Description: "Sign-in method that members must use: `none`, `two_factor`, or `passkey`.",
				Validators:  []validator.String{stringvalidator.OneOf(none, "two_factor", "passkey")},
			},
		},
	}
}

func (r *signInRequirementResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := tfutil.ClientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// apply writes the requirement when the server holds another value, then
// reads the active organization back into the model.
func (r *signInRequirementResource) apply(ctx context.Context, m *resourceModel) error {
	o, err := r.client.GetActiveOrganization(ctx)
	if err != nil {
		return err
	}
	if o.SignInRequirement != m.Requirement.ValueString() {
		if err := r.client.UpdateSignInRequirement(ctx, client.UpdateSignInRequirementRequest{Requirement: m.Requirement.ValueString()}); err != nil {
			return err
		}
		if o, err = r.client.GetActiveOrganization(ctx); err != nil {
			return err
		}
	}
	m.ID = types.StringValue(o.ID)
	m.Requirement = types.StringValue(o.SignInRequirement)
	return nil
}

func (r *signInRequirementResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan resourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.apply(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Setting the sign-in requirement", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read removes the resource from the state when the API key acts in another
// organization than the one in the state, so that the next apply sets the
// requirement of the active organization.
func (r *signInRequirementResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state resourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	o, err := r.client.GetActiveOrganization(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading the sign-in requirement", err.Error())
		return
	}
	if o.ID != state.ID.ValueString() {
		resp.State.RemoveResource(ctx)
		return
	}
	state.Requirement = types.StringValue(o.SignInRequirement)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *signInRequirementResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan resourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.apply(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Setting the sign-in requirement", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete sets the requirement back to none.
func (r *signInRequirementResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	m := resourceModel{Requirement: types.StringValue(none)}
	if err := r.apply(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Setting the sign-in requirement back to none", err.Error())
	}
}

// ImportState accepts the id of the active organization. Read removes any
// other id, so the import of another organization fails.
func (r *signInRequirementResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
