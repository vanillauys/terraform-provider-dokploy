package gitproviders

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
	"github.com/vanillauys/terraform-provider-dokploy/internal/tfutil"
)

var (
	_ datasource.DataSource                     = (*azureDevopsDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*azureDevopsDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*azureDevopsDataSource)(nil)
)

type azureDevopsDataSource struct{ client *client.Client }

func NewAzureDevopsDataSource() datasource.DataSource { return &azureDevopsDataSource{} }

type azureDevopsModel struct {
	ID                     types.String `tfsdk:"id"`
	Name                   types.String `tfsdk:"name"`
	GitProviderID          types.String `tfsdk:"git_provider_id"`
	OrganizationURL        types.String `tfsdk:"organization_url"`
	SharedWithOrganization types.Bool   `tfsdk:"shared_with_organization"`
	CreatedAt              types.String `tfsdk:"created_at"`
}

func (d *azureDevopsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_azure_devops_provider"
}

func (d *azureDevopsDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return exactlyOneOfIDOrName()
}

func (d *azureDevopsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Looks up an Azure DevOps connection that is registered in Dokploy (Git > Azure DevOps), so that " +
			"the `azure_devops` source of an application or a compose does not hold a hardcoded id. " +
			"Dokploy v0.31.13 added this data source.\n\n" +
			"~> **`id` is the `azureDevopsId`, not the `gitProviderId`.** An application references the Azure DevOps record.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional: true, Computed: true,
				Description: "The `azureDevopsId`. Set it for a lookup by id, or leave it unset and set `name`.",
			},
			"name": schema.StringAttribute{
				Optional: true, Computed: true,
				Description: "Provider name as shown in Dokploy. Set exactly one of `id` or `name`.",
			},
			"git_provider_id":          schema.StringAttribute{Computed: true, Description: "Id of the generic git-provider record."},
			"organization_url":         schema.StringAttribute{Computed: true, Description: "URL of the Azure DevOps organization."},
			"shared_with_organization": schema.BoolAttribute{Computed: true, Description: "Whether the provider is shared with the whole organization."},
			"created_at":               schema.StringAttribute{Computed: true, Description: "Creation timestamp from the server."},
		},
	}
}

func (d *azureDevopsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := tfutil.ClientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *azureDevopsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config azureDevopsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := find(ctx, d.client, "azure-devops", "Azure DevOps", config.ID.ValueString(), config.Name.ValueString(),
		func(p client.GitProviderSummary) string { return p.AzureDevops.AzureDevopsID })
	if err != nil {
		resp.Diagnostics.AddError("Finding the Azure DevOps provider", err.Error())
		return
	}
	config.ID = types.StringValue(found.AzureDevops.AzureDevopsID)
	config.Name = types.StringValue(found.Name)
	config.GitProviderID = types.StringValue(found.GitProviderID)
	config.OrganizationURL = types.StringValue(found.AzureDevops.OrganizationURL)
	config.SharedWithOrganization = types.BoolValue(found.SharedWithOrganization)
	config.CreatedAt = types.StringValue(found.CreatedAt)
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
