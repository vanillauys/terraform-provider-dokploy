// Package azuredevopsprovider holds the dokploy_azure_devops_provider resource.
package azuredevopsprovider

import (
	"context"
	"errors"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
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
	_ resource.Resource                = (*azureDevopsResource)(nil)
	_ resource.ResourceWithConfigure   = (*azureDevopsResource)(nil)
	_ resource.ResourceWithImportState = (*azureDevopsResource)(nil)
)

type azureDevopsResource struct{ client *client.Client }

func NewResource() resource.Resource { return &azureDevopsResource{} }

type resourceModel struct {
	ID                           types.String `tfsdk:"id"`
	GitProviderID                types.String `tfsdk:"git_provider_id"`
	Name                         types.String `tfsdk:"name"`
	OrganizationURL              types.String `tfsdk:"organization_url"`
	PersonalAccessToken          types.String `tfsdk:"personal_access_token"`
	PersonalAccessTokenWo        types.String `tfsdk:"personal_access_token_wo"`
	PersonalAccessTokenWoVersion types.Int64  `tfsdk:"personal_access_token_wo_version"`
	VerifyConnection             types.Bool   `tfsdk:"verify_connection"`
	CreatedAt                    types.String `tfsdk:"created_at"`

	SharedWithOrganization types.Bool `tfsdk:"shared_with_organization"`
}

func (r *azureDevopsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_azure_devops_provider"
}

func (r *azureDevopsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"shared_with_organization": tfutil.SharedWithOrganizationAttribute(),
		"id": schema.StringAttribute{
			Computed:      true,
			Description:   "The `azureDevopsId`. The `azure_devops.azure_devops_id` of an application or a compose references it.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"git_provider_id": schema.StringAttribute{
			Computed:      true,
			Description:   "Id of the generic git-provider record that owns this Azure DevOps record.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"name": schema.StringAttribute{Required: true, Description: "Display name. Dokploy does not enforce a unique name."},
		"organization_url": schema.StringAttribute{
			Required: true,
			Description: "URL of the Azure DevOps organization, for example `https://dev.azure.com/example`, " +
				"without a trailing slash.",
			Validators: []validator.String{stringvalidator.RegexMatches(regexp.MustCompile(`^https?://.*[^/]$`),
				"must be an http or https URL without a trailing slash")},
		},
		"personal_access_token": schema.StringAttribute{
			Optional: true, Sensitive: true,
			Description: "Personal access token with read access to the code of the organization. " +
				"Set this attribute or `personal_access_token_wo`.",
		},
		"verify_connection": tfutil.VerifyConnectionAttribute("azureDevops.testConnection", true,
			"The test lists the repositories of the organization, so the Dokploy server must reach `organization_url`."),
		"created_at": schema.StringAttribute{
			Computed:      true,
			Description:   "Creation timestamp from the server.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
	}
	for name, attr := range tfutil.WriteOnlyCompanions("personal_access_token", tfutil.WriteOnlyOptions{ExactlyOne: true}) {
		attrs[name] = attr
	}
	resp.Schema = schema.Schema{
		Description: "An Azure DevOps connection (Git > Azure DevOps): a personal access token that lets Dokploy " +
			"list and clone the repositories of one organization. Applications and composes then use the " +
			"`azure_devops` source block with this record's `id`. Dokploy v0.31.13 added this resource.\n\n" +
			"~> **Dokploy never returns the token.** The provider keeps `personal_access_token` from the " +
			"configuration, so it cannot detect a token change made outside Terraform, and `terraform import` " +
			"leaves it `null`. The `personal_access_token_wo` companion keeps the token out of the Terraform state.",
		Attributes: attrs,
	}
}

func (r *azureDevopsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := tfutil.ClientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// flatten leaves personal_access_token alone: the server never returns it.
func flatten(p *client.AzureDevopsProvider, m *resourceModel) {
	m.ID = types.StringValue(p.AzureDevopsID)
	m.GitProviderID = types.StringValue(p.GitProviderID)
	m.Name = types.StringValue(p.GitProvider.Name)
	m.OrganizationURL = types.StringValue(p.OrganizationURL)
	m.CreatedAt = types.StringValue(p.GitProvider.CreatedAt)
	m.SharedWithOrganization = types.BoolValue(p.GitProvider.SharedWithOrganization)
}

func (r *azureDevopsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, cfg resourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := r.client.CreateAzureDevops(ctx, client.CreateAzureDevopsRequest{
		Name:                plan.Name.ValueString(),
		OrganizationURL:     plan.OrganizationURL.ValueString(),
		PersonalAccessToken: tfutil.SecretToCreate(plan.PersonalAccessToken, cfg.PersonalAccessTokenWo),
	})
	if err != nil {
		resp.Diagnostics.AddError("Creating Azure DevOps provider", err.Error())
		return
	}
	tfutil.ApplyShare(ctx, &resp.Diagnostics, r.client, &created.GitProvider, plan.SharedWithOrganization)
	flatten(created, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	r.verify(ctx, plan, &resp.Diagnostics)
}

// verify runs azureDevops.testConnection with the id of the stored record,
// so the server tests the stored token.
func (r *azureDevopsResource) verify(ctx context.Context, plan resourceModel, diags *diag.Diagnostics) {
	tfutil.VerifyConnection(ctx, diags, r.client, plan.VerifyConnection, "azureDevops.testConnection", "Azure DevOps",
		map[string]string{"azureDevopsId": plan.ID.ValueString(), "organizationUrl": plan.OrganizationURL.ValueString()})
}

func (r *azureDevopsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state resourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := r.client.GetAzureDevops(ctx, state.ID.ValueString())
	if err != nil {
		if errors.Is(err, client.ErrNotFound) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Reading Azure DevOps provider", err.Error())
		return
	}
	flatten(p, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *azureDevopsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state, cfg resourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// "" keeps the stored token (client.UpdateAzureDevopsRequest).
	token, send := tfutil.SecretToUpdate(plan.PersonalAccessToken, cfg.PersonalAccessTokenWo, state.PersonalAccessToken,
		plan.PersonalAccessTokenWoVersion, state.PersonalAccessTokenWoVersion)
	if !send {
		token = ""
	}
	if err := r.client.UpdateAzureDevops(ctx, client.UpdateAzureDevopsRequest{
		AzureDevopsID:       plan.ID.ValueString(),
		Name:                plan.Name.ValueString(),
		OrganizationURL:     plan.OrganizationURL.ValueString(),
		PersonalAccessToken: token,
	}); err != nil {
		resp.Diagnostics.AddError("Updating Azure DevOps provider", err.Error())
		return
	}
	p, err := r.client.GetAzureDevops(ctx, plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading Azure DevOps provider after update", err.Error())
		return
	}
	tfutil.ApplyShare(ctx, &resp.Diagnostics, r.client, &p.GitProvider, plan.SharedWithOrganization)
	flatten(p, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	r.verify(ctx, plan, &resp.Diagnostics)
}

func (r *azureDevopsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state resourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.RemoveGitProvider(ctx, state.GitProviderID.ValueString()); err != nil && !errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddError("Deleting Azure DevOps provider", err.Error())
	}
}

func (r *azureDevopsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
