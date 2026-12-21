package client

import (
	"context"
	"fmt"
	"net/url"
)

// AzureDevopsProvider is one Azure DevOps connection registered in Dokploy
// (Git > Azure DevOps, v0.31.13). It authenticates with a personal access
// token, so it needs no browser step.
//
// azureDevops.one strips personalAccessToken from the record, so the token
// can never be read back.
type AzureDevopsProvider struct {
	AzureDevopsID   string      `json:"azureDevopsId"`
	OrganizationURL string      `json:"organizationUrl"`
	GitProviderID   string      `json:"gitProviderId"`
	GitProvider     GitProvider `json:"gitProvider"`
}

// CreateAzureDevopsRequest. Every field is required. The server removes a
// trailing slash from organizationUrl.
type CreateAzureDevopsRequest struct {
	Name                string `json:"name"`
	OrganizationURL     string `json:"organizationUrl"`
	PersonalAccessToken string `json:"personalAccessToken"`
}

// UpdateAzureDevopsRequest. The server keeps the stored token when
// personalAccessToken is "" or absent, so "" means "no change".
type UpdateAzureDevopsRequest struct {
	AzureDevopsID       string `json:"azureDevopsId"`
	Name                string `json:"name"`
	OrganizationURL     string `json:"organizationUrl"`
	PersonalAccessToken string `json:"personalAccessToken"`
}

// CreateAzureDevops creates a provider and returns it. azureDevops.create
// returns no body, so the new id is the one that azureDevops.azureDevopsProviders
// lists after the call and did not list before it.
func (c *Client) CreateAzureDevops(ctx context.Context, req CreateAzureDevopsRequest) (*AzureDevopsProvider, error) {
	before, err := c.listAzureDevopsIDs(ctx)
	if err != nil {
		return nil, err
	}
	if err := c.Post(ctx, "/azureDevops.create", req, nil); err != nil {
		return nil, err
	}
	after, err := c.listAzureDevopsIDs(ctx)
	if err != nil {
		return nil, err
	}
	var added []string
	for id := range after {
		if !before[id] {
			added = append(added, id)
		}
	}
	for _, id := range added {
		p, err := c.GetAzureDevops(ctx, id)
		if err != nil {
			return nil, err
		}
		if len(added) == 1 || (p.GitProvider.Name == req.Name && p.OrganizationURL == req.OrganizationURL) {
			return p, nil
		}
	}
	return nil, fmt.Errorf("azureDevops.create: cannot find the new provider %q in azureDevops.azureDevopsProviders", req.Name)
}

func (c *Client) listAzureDevopsIDs(ctx context.Context) (map[string]bool, error) {
	var ps []struct {
		AzureDevopsID string `json:"azureDevopsId"`
	}
	if err := c.Get(ctx, "/azureDevops.azureDevopsProviders", nil, &ps); err != nil {
		return nil, err
	}
	ids := make(map[string]bool, len(ps))
	for _, p := range ps {
		ids[p.AzureDevopsID] = true
	}
	return ids, nil
}

func (c *Client) GetAzureDevops(ctx context.Context, id string) (*AzureDevopsProvider, error) {
	var p AzureDevopsProvider
	if err := c.Get(ctx, "/azureDevops.one", url.Values{"azureDevopsId": {id}}, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (c *Client) UpdateAzureDevops(ctx context.Context, req UpdateAzureDevopsRequest) error {
	return c.Post(ctx, "/azureDevops.update", req, nil)
}
