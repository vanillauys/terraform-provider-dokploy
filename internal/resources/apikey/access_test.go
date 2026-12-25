package apikey

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
)

func ids(values ...string) types.Set {
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}
	return types.SetValueMust(types.StringType, elems)
}

func TestAccessRequest(t *testing.T) {
	yes := types.BoolValue(true)
	all := &capabilitiesModel{yes, yes, yes, yes, yes, yes, yes, yes, yes, yes}
	for _, tc := range []struct {
		name  string
		model *accessModel
		want  *client.APIKeyAccess
	}{
		{"full access", nil, nil},
		{"read-only", &accessModel{Type: types.StringValue("readOnly")}, &client.APIKeyAccess{Type: "readOnly"}},
		// The type can be unknown when Terraform validates the configuration.
		{"read-only ignores capabilities", &accessModel{Type: types.StringValue("readOnly"), Capabilities: all}, &client.APIKeyAccess{Type: "readOnly"}},
		{"custom without capabilities", &accessModel{Type: types.StringValue("custom")},
			&client.APIKeyAccess{Type: "custom", Capabilities: &client.APIKeyCapabilities{}}},
		{"custom with everything", &accessModel{Type: types.StringValue("custom"), Capabilities: all,
			Resources: &resourcesModel{ids("p2", "p1"), ids("e1"), ids()}},
			&client.APIKeyAccess{Type: "custom",
				Capabilities: &client.APIKeyCapabilities{
					CanCreateProjects: true, CanDeleteProjects: true, CanCreateEnvironments: true, CanDeleteEnvironments: true,
					CanCreateServices: true, CanDeleteServices: true, CanAccessToDocker: true, CanAccessToTraefikFiles: true,
					CanAccessToSSHKeys: true, CanAccessToGitProviders: true,
				},
				// An empty list selects nothing. It must not become null.
				Resources: &client.APIKeyResources{
					AccessedProjects: []string{"p1", "p2"}, AccessedEnvironments: []string{"e1"}, AccessedServices: []string{},
				}}},
	} {
		if got := accessRequest(tc.model); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: request = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// Each capability reaches the request field of the same name: a crossed pair
// would give the key a permission that the configuration did not ask for.
func TestCapabilitiesRequestMapsEachField(t *testing.T) {
	model := reflect.TypeFor[capabilitiesModel]()
	for i := range model.NumField() {
		var m capabilitiesModel
		reflect.ValueOf(&m).Elem().Field(i).Set(reflect.ValueOf(types.BoolValue(true)))
		got := reflect.ValueOf(*capabilitiesRequest(&m))
		for j := range got.NumField() {
			name := strings.Replace(got.Type().Field(j).Name, "CanAccessTo", "CanAccess", 1)
			if want := name == model.Field(i).Name; got.Field(j).Bool() != want {
				t.Errorf("%s = true sent %s = %v", model.Field(i).Name, name, got.Field(j).Bool())
			}
		}
	}
}

// A server before v0.32.0 ignores access and creates a key with full access.
// The provider must delete that key and report the error.
func TestConfirmAccessDeletesAnUnrestrictedKey(t *testing.T) {
	for _, tc := range []struct {
		name, access string
		deleteStatus int
		wantDeleted  bool
		wantErr      string
	}{
		{"restricted", `{"type":"readOnly","resources":null}`, http.StatusOK, false, ""},
		{"ignored", `null`, http.StatusOK, true, "The provider deleted the key"},
		{"ignored, delete fails", `null`, http.StatusForbidden, true, "could not delete the key k1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deleted := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/user.get":
					_, _ = w.Write([]byte(`{"id":"m1","userId":"u1","organizationId":"o1","role":"owner","createdAt":"t",
						"user":{"id":"u1","email":"a@example.com","apiKeys":[{"id":"k1","name":"ci","enabled":true,"createdAt":"t","access":` + tc.access + `}]}}`))
				case "/api/user.deleteApiKey":
					deleted = true
					w.WriteHeader(tc.deleteStatus)
					_, _ = w.Write([]byte(`true`))
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
			}))
			defer srv.Close()
			c, err := client.New(srv.URL, "key", false, "test")
			if err != nil {
				t.Fatal(err)
			}
			err = (&apiKeyResource{client: c}).confirmAccess(context.Background(), "k1")
			if deleted != tc.wantDeleted {
				t.Errorf("deleted = %v, want %v", deleted, tc.wantDeleted)
			}
			if (err == nil) != (tc.wantErr == "") || (err != nil && !strings.Contains(err.Error(), tc.wantErr)) {
				t.Errorf("err = %v, want %q", err, tc.wantErr)
			}
		})
	}
}
