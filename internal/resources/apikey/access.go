package apikey

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
	"github.com/vanillauys/terraform-provider-dokploy/internal/tfutil"
)

// The access block (v0.32.0) is write-once, like the rest of the key: no
// endpoint updates it. The state holds what the configuration says, not what
// the server returns, because the server adds each id that the key creates to
// the stored resource lists. A read of those lists would show drift, and the
// fix for that drift would replace the key.

type accessModel struct {
	Type         types.String       `tfsdk:"type"`
	Capabilities *capabilitiesModel `tfsdk:"capabilities"`
	Resources    *resourcesModel    `tfsdk:"resources"`
}

type capabilitiesModel struct {
	CanCreateProjects     types.Bool `tfsdk:"can_create_projects"`
	CanDeleteProjects     types.Bool `tfsdk:"can_delete_projects"`
	CanCreateEnvironments types.Bool `tfsdk:"can_create_environments"`
	CanDeleteEnvironments types.Bool `tfsdk:"can_delete_environments"`
	CanCreateServices     types.Bool `tfsdk:"can_create_services"`
	CanDeleteServices     types.Bool `tfsdk:"can_delete_services"`
	CanAccessDocker       types.Bool `tfsdk:"can_access_docker"`
	CanAccessTraefikFiles types.Bool `tfsdk:"can_access_traefik_files"`
	CanAccessSSHKeys      types.Bool `tfsdk:"can_access_ssh_keys"`
	CanAccessGitProviders types.Bool `tfsdk:"can_access_git_providers"`
}

type resourcesModel struct {
	AccessedProjects     types.Set `tfsdk:"accessed_projects"`
	AccessedEnvironments types.Set `tfsdk:"accessed_environments"`
	AccessedServices     types.Set `tfsdk:"accessed_services"`
}

func capabilityAttribute(description string) schema.Attribute {
	return schema.BoolAttribute{
		Optional: true, Computed: true, Default: booldefault.StaticBool(false),
		Description: description + " Defaults to `false`.",
	}
}

func resourceIDsAttribute(what string) schema.Attribute {
	return schema.SetAttribute{
		Optional: true, Computed: true, ElementType: types.StringType,
		Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, nil)),
		Description: "Ids of the " + what + " that the key reaches. Defaults to an empty set, which selects none.",
		Validators:  []validator.Set{setvalidator.NoNullValues()},
	}
}

func accessAttribute() schema.Attribute {
	return schema.SingleNestedAttribute{
		Optional: true,
		Description: "Limits what the key can do. It never adds to the permissions of the user. Omit it for a key with " +
			"all the permissions of the user. Dokploy v0.32.0 added this attribute.",
		PlanModifiers: []planmodifier.Object{objectplanmodifier.RequiresReplace()},
		Attributes: map[string]schema.Attribute{
			"type": schema.StringAttribute{
				Required: true,
				Description: "Kind of access: `readOnly` for a key that only reads, or `custom` for a key with the listed " +
					"`capabilities`.",
				Validators: []validator.String{stringvalidator.OneOf(client.APIKeyAccessTypes...)},
			},
			"capabilities": schema.SingleNestedAttribute{
				Optional: true,
				Description: "What a `custom` key can do. Not valid with `readOnly`. If you omit it, a `custom` key has none " +
					"of these capabilities.",
				Attributes: map[string]schema.Attribute{
					"can_create_projects":      capabilityAttribute("The key can create projects."),
					"can_delete_projects":      capabilityAttribute("The key can delete projects."),
					"can_create_environments":  capabilityAttribute("The key can create environments."),
					"can_delete_environments":  capabilityAttribute("The key can delete environments."),
					"can_create_services":      capabilityAttribute("The key can create services."),
					"can_delete_services":      capabilityAttribute("The key can delete services."),
					"can_access_docker":        capabilityAttribute("The key can reach the Docker section."),
					"can_access_traefik_files": capabilityAttribute("The key can reach the Traefik file editor."),
					"can_access_ssh_keys":      capabilityAttribute("The key can manage SSH keys."),
					"can_access_git_providers": capabilityAttribute("The key can manage Git providers."),
				},
			},
			"resources": schema.SingleNestedAttribute{
				Optional: true,
				Description: "The projects, environments, and services that the key reaches. Omit it for everything that the " +
					"user reaches. Each set is exact: a project id does not select the environments or the services of that " +
					"project. Dokploy adds each item that the key itself creates, and the state does not show those items.",
				Attributes: map[string]schema.Attribute{
					"accessed_projects":     resourceIDsAttribute("projects"),
					"accessed_environments": resourceIDsAttribute("environments"),
					"accessed_services":     resourceIDsAttribute("services"),
				},
			},
		},
	}
}

// ValidateConfig rejects capabilities on a read-only key: the server drops
// them without an error, so the key could not do what the configuration says.
func (r *apiKeyResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var accessType types.String
	var capabilities types.Object
	access := path.Root("access")
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, access.AtName("type"), &accessType)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, access.AtName("capabilities"), &capabilities)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if accessType.ValueString() == "readOnly" && !capabilities.IsNull() {
		resp.Diagnostics.AddAttributeError(access.AtName("capabilities"), "Capabilities on a read-only key",
			"A key with type = \"readOnly\" has no capabilities. Remove the block, or set type = \"custom\".")
	}
}

// accessRequest maps the block onto the request. nil selects full access.
func accessRequest(m *accessModel) *client.APIKeyAccess {
	if m == nil {
		return nil
	}
	req := &client.APIKeyAccess{Type: m.Type.ValueString()}
	if req.Type == "custom" {
		req.Capabilities = capabilitiesRequest(m.Capabilities)
	}
	if s := m.Resources; s != nil {
		req.Resources = &client.APIKeyResources{
			AccessedProjects:     tfutil.SetStrings(s.AccessedProjects),
			AccessedEnvironments: tfutil.SetStrings(s.AccessedEnvironments),
			AccessedServices:     tfutil.SetStrings(s.AccessedServices),
		}
	}
	return req
}

// capabilitiesRequest maps an absent block onto a key with no capability.
func capabilitiesRequest(m *capabilitiesModel) *client.APIKeyCapabilities {
	if m == nil {
		return &client.APIKeyCapabilities{}
	}
	return &client.APIKeyCapabilities{
		CanCreateProjects:       m.CanCreateProjects.ValueBool(),
		CanDeleteProjects:       m.CanDeleteProjects.ValueBool(),
		CanCreateEnvironments:   m.CanCreateEnvironments.ValueBool(),
		CanDeleteEnvironments:   m.CanDeleteEnvironments.ValueBool(),
		CanCreateServices:       m.CanCreateServices.ValueBool(),
		CanDeleteServices:       m.CanDeleteServices.ValueBool(),
		CanAccessToDocker:       m.CanAccessDocker.ValueBool(),
		CanAccessToTraefikFiles: m.CanAccessTraefikFiles.ValueBool(),
		CanAccessToSSHKeys:      m.CanAccessSSHKeys.ValueBool(),
		CanAccessToGitProviders: m.CanAccessGitProviders.ValueBool(),
	}
}

// confirmAccess reads the new key back. A server before v0.32.0 ignores
// access without an error and creates a key with full access. That key must
// not stay, so confirmAccess deletes it.
func (r *apiKeyResource) confirmAccess(ctx context.Context, id string) error {
	keys, err := r.client.ListAPIKeys(ctx)
	if err == nil {
		for _, k := range keys {
			if k.ID == id && k.Access != nil {
				return nil
			}
		}
		err = errors.New("the server created the key without the access limits; access needs Dokploy v0.32.0 or later")
	}
	if deleteErr := r.client.DeleteAPIKey(ctx, id); deleteErr != nil {
		return fmt.Errorf("%w. The provider could not delete the key %s, so delete it in the Dokploy UI: %w", err, id, deleteErr)
	}
	return fmt.Errorf("%w. The provider deleted the key", err)
}
