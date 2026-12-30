package bitbucketprovider

import (
	"context"
	"maps"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
)

func TestSchemaValidates(t *testing.T) {
	ctx := context.Background()
	var resp resource.SchemaResponse
	(&bitbucketResource{}).Schema(ctx, resource.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Schema(): %v", resp.Diagnostics)
	}
	if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
		t.Errorf("ValidateImplementation(): %v", diags)
	}
}

// TestVerifyRequest pins the keys that bitbucket.testConnection needs besides
// the id: without a workspace or a username, every test fails.
func TestVerifyRequest(t *testing.T) {
	id := types.StringValue("bb1")
	for name, tc := range map[string]struct {
		plan resourceModel
		want map[string]string
	}{
		"app password":  {resourceModel{ID: id, Username: types.StringValue("me")}, map[string]string{"bitbucketId": "bb1", "bitbucketUsername": "me"}},
		"api token":     {resourceModel{ID: id, Email: types.StringValue("me@example.com"), WorkspaceName: types.StringValue("acme")}, map[string]string{"bitbucketId": "bb1", "workspaceName": "acme"}},
		"both are sent": {resourceModel{ID: id, Username: types.StringValue("me"), WorkspaceName: types.StringValue("acme")}, map[string]string{"bitbucketId": "bb1", "bitbucketUsername": "me", "workspaceName": "acme"}},
	} {
		if got := verifyRequest(tc.plan); !maps.Equal(got, tc.want) {
			t.Errorf("%s: verifyRequest = %v, want %v", name, got, tc.want)
		}
	}
}

// TestSecretForUpdate pins the three outcomes of the full-body update.
func TestSecretForUpdate(t *testing.T) {
	null := types.StringNull()
	if got := secretForUpdate(types.StringValue("new"), null, types.StringValue("old"), types.Int64Null(), types.Int64Null(), "stored"); got != "new" {
		t.Errorf("plain attribute = %q, want new", got)
	}
	if got := secretForUpdate(null, types.StringValue("wo"), null, types.Int64Value(1), types.Int64Value(1), "stored"); got != "stored" {
		t.Errorf("unchanged companion = %q, want the stored value resent", got)
	}
	if got := secretForUpdate(null, types.StringValue("wo2"), null, types.Int64Value(2), types.Int64Value(1), "stored"); got != "wo2" {
		t.Errorf("new version = %q, want wo2", got)
	}
	if got := secretForUpdate(null, null, null, types.Int64Null(), types.Int64Null(), "stored"); got != "" {
		t.Errorf("shape not in use = %q, want \"\"", got)
	}
}

func TestFlattenCollapsesTheUnusedShape(t *testing.T) {
	var m resourceModel
	flatten(&client.BitbucketProvider{BitbucketID: "bb1", BitbucketUsername: "u", AppPassword: "p"}, &m)
	if !m.Email.IsNull() || !m.APIToken.IsNull() || !m.WorkspaceName.IsNull() || m.Username.ValueString() != "u" {
		t.Errorf("flatten() = %+v", m)
	}
}
