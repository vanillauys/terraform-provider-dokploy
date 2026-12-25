package previewdeployment

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
)

func TestSchemaValidates(t *testing.T) {
	ctx := context.Background()
	var resp resource.SchemaResponse
	(&previewResource{}).Schema(ctx, resource.SchemaRequest{}, &resp)
	if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
		t.Errorf("ValidateImplementation(): %v", diags)
	}
}

func TestFlattenURL(t *testing.T) {
	branch := "main"
	p := client.PreviewDeployment{PreviewDeploymentID: "p1", ApplicationID: "a1", Branch: &branch}
	var m resourceModel
	flatten(&p, &m)
	if !m.URL.IsNull() || m.Branch.ValueString() != "main" || !m.Tag.IsNull() {
		t.Errorf("without a domain: %+v", m)
	}
	p.Domain = &client.Domain{Host: "x.example.com"}
	flatten(&p, &m)
	if got := m.URL.ValueString(); got != "http://x.example.com" {
		t.Errorf("url = %q", got)
	}
	p.Domain.HTTPS = true
	flatten(&p, &m)
	if got := m.URL.ValueString(); got != "https://x.example.com" {
		t.Errorf("url = %q", got)
	}
}

func TestFindSkipsPullRequestsAndOtherSources(t *testing.T) {
	main, dev, pr := "main", "dev", "42"
	ps := []client.PreviewDeployment{
		{PreviewDeploymentID: "pull-request", Branch: &main, PullRequestID: &pr},
		{PreviewDeploymentID: "tag", ImageTag: &main},
		{PreviewDeploymentID: "dev", Branch: &dev},
	}
	want := resourceModel{Branch: types.StringValue("main")}
	if p := find(ps, want); p != nil {
		t.Errorf("find = %s, want nil", p.PreviewDeploymentID)
	}
	ps = append(ps, client.PreviewDeployment{PreviewDeploymentID: "main", Branch: &main})
	if p := find(ps, want); p == nil || p.PreviewDeploymentID != "main" {
		t.Errorf("find = %+v, want the preview of the branch", p)
	}
}
