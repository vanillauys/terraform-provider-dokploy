package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// azureDevopsJSON is the shape azureDevops.one returned on a v0.31.13 rig
// (2026-12-21). It has no personalAccessToken.
const azureDevopsJSON = `{
  "azureDevopsId": "xrn5WbhWMscwUnv-zabIP",
  "organizationUrl": "https://dev.azure.com/example",
  "gitProviderId": "vNksPhuvXru_oW6D1JxSB",
  "gitProvider": {
    "gitProviderId": "vNksPhuvXru_oW6D1JxSB",
    "name": "probe",
    "providerType": "azure-devops",
    "createdAt": "2026-12-21T10:05:53.193Z",
    "organizationId": "OFeKbnvnA1fiQfo99SIxd",
    "userId": "jVebEFsMiQwiulU9FFRGfJFUvwr3dVlj",
    "sharedWithOrganization": true,
    "excludedRepositories": []
  }
}`

// TestCreateAzureDevops pins the id lookup: azureDevops.create returns no
// body, so the client takes the id that the list shows only after the call.
func TestCreateAzureDevops(t *testing.T) {
	created := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/azureDevops.azureDevopsProviders":
			if created {
				_, _ = w.Write([]byte(`[{"azureDevopsId":"old"},{"azureDevopsId":"xrn5WbhWMscwUnv-zabIP"}]`))
			} else {
				_, _ = w.Write([]byte(`[{"azureDevopsId":"old"}]`))
			}
		case r.Method == http.MethodPost && r.URL.Path == "/api/azureDevops.create":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode create body: %v", err)
			}
			if body["name"] != "probe" || body["organizationUrl"] != "https://dev.azure.com/example" || body["personalAccessToken"] != "pat" {
				t.Errorf("create body = %v", body)
			}
			created = true
		case r.Method == http.MethodGet && r.URL.Path == "/api/azureDevops.one":
			if got := r.URL.Query().Get("azureDevopsId"); got != "xrn5WbhWMscwUnv-zabIP" {
				t.Errorf("azureDevops.one id = %q", got)
			}
			_, _ = w.Write([]byte(azureDevopsJSON))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p, err := testClient(t, srv).CreateAzureDevops(context.Background(), CreateAzureDevopsRequest{
		Name: "probe", OrganizationURL: "https://dev.azure.com/example", PersonalAccessToken: "pat",
	})
	if err != nil {
		t.Fatalf("CreateAzureDevops: %v", err)
	}
	if p.AzureDevopsID != "xrn5WbhWMscwUnv-zabIP" || p.OrganizationURL != "https://dev.azure.com/example" ||
		p.GitProviderID != "vNksPhuvXru_oW6D1JxSB" {
		t.Errorf("provider = %+v", p)
	}
	g := p.GitProvider
	if g.GitProviderID != "vNksPhuvXru_oW6D1JxSB" || g.Name != "probe" || g.ProviderType != "azure-devops" ||
		g.CreatedAt != "2026-12-21T10:05:53.193Z" || g.OrganizationID != "OFeKbnvnA1fiQfo99SIxd" || !g.SharedWithOrganization {
		t.Errorf("gitProvider = %+v", g)
	}
}

func TestUpdateAzureDevops(t *testing.T) {
	srv := testRoutes(t, route{Method: http.MethodPost, Path: "/api/azureDevops.update", Status: 200, Body: "null"})
	defer srv.Close()
	if err := testClient(t, srv).UpdateAzureDevops(context.Background(), UpdateAzureDevopsRequest{AzureDevopsID: "a", Name: "n"}); err != nil {
		t.Fatalf("UpdateAzureDevops: %v", err)
	}
}
