package environment

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
	"github.com/vanillauys/terraform-provider-dokploy/internal/lookup"
	resenvironment "github.com/vanillauys/terraform-provider-dokploy/internal/resources/environment"
	"github.com/vanillauys/terraform-provider-dokploy/internal/tfutil"
)

var (
	_ datasource.DataSource                     = (*environmentDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*environmentDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*environmentDataSource)(nil)
)

type environmentDataSource struct {
	client *client.Client
}

type dataSourceModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Env         types.String `tfsdk:"env"`
	IsDefault   types.Bool   `tfsdk:"is_default"`
	AssignedTo  types.String `tfsdk:"assigned_to"`
}

func NewDataSource() datasource.DataSource { return &environmentDataSource{} }

func (d *environmentDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment"
}

func (d *environmentDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Look up a Dokploy environment by id, or by name within a project. For the default environment, `dokploy_project.production_environment_id` gives the id without a lookup.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Environment id. Set this attribute, or set both `project_id` and `name`.",
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Id of the project to search. Required with `name`.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Exact environment name. The lookup searches within `project_id` and errors when zero or many environments match. Dokploy does not enforce unique names.",
			},
			"description": schema.StringAttribute{Computed: true, Description: "Free-form description."},
			// Marked sensitive, unlike the resource's `env`. On the resource
			// the value is authored by the practitioner, who can decide what
			// it holds; here it is whatever anyone put in the Dokploy UI —
			// commonly database URLs and API tokens — and a data-source
			// consumer has no way to mark it sensitive themselves. Sensitive
			// keeps it out of plan output; note that Terraform state is still
			// unencrypted, hence the wording below. The sibling
			// `dokploy_postgres` data source makes the same call more bluntly
			// by not exposing the database password at all.
			"env": schema.StringAttribute{
				Computed:  true,
				Sensitive: true,
				Description: "Variables of this environment, exactly as Dokploy stores them. A service reads one with `${{environment.KEY}}` in its own `env`. " +
					"The attribute is sensitive because it usually holds credentials that this provider did not write. The plan output redacts it, but the state stores it in plain text, like all Terraform data.",
			},
			"is_default":  schema.BoolAttribute{Computed: true, Description: "True for the `production` environment that Dokploy creates with each project."},
			"assigned_to": schema.StringAttribute{Computed: true, Description: tfutil.AssignedToDescription},
		},
	}
}

func (d *environmentDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
		// project_id only means anything as the scope for a name search.
		datasourcevalidator.RequiredTogether(path.MatchRoot("project_id"), path.MatchRoot("name")),
	}
}

func (d *environmentDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := tfutil.ClientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

// FindByName does the client-side exact-match filter the spec prescribes
// where the API has no lookup query. It errors on multiple matches: Dokploy
// permits two environments in one project to share a name, so taking the
// first would silently bind to an arbitrary one.
//
// This builds on lookup.Find rather than lookup.ByName: the latter returns
// a bare id, but callers here need the full matched record (and this
// package's own "environments"/"project" wording, not ByName's generic
// "services"/"environment" phrasing) — exactly the gap lookup.Find exists
// to close (wave-2 task 9 carry item C2).
func FindByName(envs []client.Environment, name string) (*client.Environment, error) {
	e, err := lookup.Find(envs, func(e client.Environment) bool { return e.Name == name })
	switch {
	case errors.Is(err, lookup.ErrMultipleMatches):
		return nil, fmt.Errorf("multiple environments named %q in this project; look it up by id instead", name)
	case errors.Is(err, lookup.ErrNoMatch):
		return nil, fmt.Errorf("no environment named %q in this project", name)
	case err != nil:
		return nil, err
	}
	return &e, nil
}

func (d *environmentDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config dataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := config.ID.ValueString()
	if config.ID.IsNull() {
		envs, err := d.client.ListEnvironments(ctx, config.ProjectID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Listing environments", err.Error())
			return
		}
		match, err := FindByName(envs, config.Name.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Looking up environment by name", err.Error())
			return
		}
		id = match.EnvironmentID
	}

	// Always finish with environment.one: environment.byProjectId omits both
	// `env` and `projectId` from its rows, so a name lookup that stopped at
	// the list result would report them as empty.
	e, err := d.client.GetEnvironmentWithAssignee(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Reading environment", err.Error())
		return
	}

	config.ID = types.StringValue(e.EnvironmentID)
	config.ProjectID = types.StringValue(e.ProjectID)
	config.Name = types.StringValue(e.Name)
	config.Description = resenvironment.EmptyToNull(e.Description)
	config.Env = resenvironment.EmptyToNull(e.Env)
	config.IsDefault = types.BoolValue(e.IsDefault)
	config.AssignedTo = tfutil.StringOrNull(e.AssignedTo)
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
