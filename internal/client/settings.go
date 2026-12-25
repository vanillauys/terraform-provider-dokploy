package client

import "context"

// WebServerSettings is the one webServerSettings row of the Dokploy host, as
// settings.getWebServerSettings returns it. The row also holds the metrics,
// whitelabeling, SSO, and cache-cleanup columns; the provider does not
// manage them, so the struct leaves them out.
//
// Probed live (v0.30.8, 2026-10-02). A fresh install reads host,
// letsEncryptEmail and sshPrivateKey as null, serverIp as the IP that the
// installer detected, and logCleanupCron as "0 0 * * *". host and
// letsEncryptEmail read "" after assignDomainServer writes "".
type WebServerSettings struct {
	ID                  string  `json:"id"`
	ServerIP            *string `json:"serverIp"`
	CertificateType     string  `json:"certificateType"`
	HTTPS               bool    `json:"https"`
	Host                *string `json:"host"`
	LetsEncryptEmail    *string `json:"letsEncryptEmail"`
	EnableDockerCleanup bool    `json:"enableDockerCleanup"`
	LogCleanupCron      *string `json:"logCleanupCron"`
	BuildsConcurrency   int64   `json:"buildsConcurrency"`
	// TelemetryProviderIDs (v0.31.0) is the provider selection of the Vector
	// agent on the Dokploy host. A fresh install reads [].
	TelemetryProviderIDs []string `json:"telemetryProviderIds"`
	// S3EnvAuthOrganizationID (v0.31.13) names the one organization whose
	// keyless destinations can use the IAM role or the environment
	// credentials of the Dokploy host. null means no organization can.
	S3EnvAuthOrganizationID *string `json:"s3EnvAuthOrganizationId"`
	// MCPEnabled (v0.32.0) turns on the MCP server at <host>/api/mcp.
	MCPEnabled bool `json:"mcpEnabled"`
}

// UpdateMCPSettingsRequest is the body of mcp.updateSettings (v0.32.0). Only
// the instance owner can call it. true needs an HTTPS dashboard domain (HTTP
// 400 "Set a domain with HTTPS for Dokploy first"). The setting stays on when
// the domain goes away later.
type UpdateMCPSettingsRequest struct {
	Enabled bool `json:"enabled"`
}

func (c *Client) UpdateMCPSettings(ctx context.Context, req UpdateMCPSettingsRequest) error {
	return c.Post(ctx, "/mcp.updateSettings", req, nil)
}

// UpdateS3EnvAuthRequest is the body of settings.updateS3EnvAuth (v0.31.13).
// Only the instance owner can call it. true grants the host credentials to
// the active organization of the API key, which the caller must own; false
// takes them away from every organization.
type UpdateS3EnvAuthRequest struct {
	Enabled bool `json:"enabled"`
}

func (c *Client) UpdateS3EnvAuth(ctx context.Context, req UpdateS3EnvAuthRequest) error {
	return c.Post(ctx, "/settings.updateS3EnvAuth", req, nil)
}

// AssignWebServerDomainRequest is the body of settings.assignDomainServer,
// which also rewrites the Traefik route of the Dokploy dashboard. host and
// certificateType are required; host rejects null, so "" clears it.
// letsEncryptEmail and https are dialect B (an absent key keeps the stored
// value). An explicit null clears letsEncryptEmail.
type AssignWebServerDomainRequest struct {
	Host             string  `json:"host"`
	CertificateType  string  `json:"certificateType"`
	LetsEncryptEmail *string `json:"letsEncryptEmail"`
	HTTPS            bool    `json:"https"`
}

// UpdateWebServerIPRequest is the body of settings.updateServerIp. serverIp
// rejects null and accepts "", which stores an empty IP.
type UpdateWebServerIPRequest struct {
	ServerIP string `json:"serverIp"`
}

// UpdateLogCleanupRequest is the body of settings.updateLogCleanup. The key
// is required: null stops the access-log cleanup and stores null. Since
// v0.32.0 the server rejects an invalid cron expression (HTTP 400); before
// that it stored any string.
type UpdateLogCleanupRequest struct {
	CronExpression *string `json:"cronExpression"`
}

// UpdateWebServerDockerCleanupRequest is the body of
// settings.updateDockerCleanup without serverId, which targets the Dokploy
// host. The key is required.
type UpdateWebServerDockerCleanupRequest struct {
	EnableDockerCleanup bool `json:"enableDockerCleanup"`
}

// UpdateWebServerBuildsConcurrencyRequest is the body of
// settings.updateBuildsConcurrency. The value must be 1 to 100.
type UpdateWebServerBuildsConcurrencyRequest struct {
	BuildsConcurrency int64 `json:"buildsConcurrency"`
}

func (c *Client) GetWebServerSettings(ctx context.Context) (*WebServerSettings, error) {
	var s WebServerSettings
	if err := c.Get(ctx, "/settings.getWebServerSettings", nil, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func (c *Client) AssignWebServerDomain(ctx context.Context, req AssignWebServerDomainRequest) error {
	return c.Post(ctx, "/settings.assignDomainServer", req, nil)
}

func (c *Client) UpdateWebServerIP(ctx context.Context, req UpdateWebServerIPRequest) error {
	return c.Post(ctx, "/settings.updateServerIp", req, nil)
}

func (c *Client) UpdateLogCleanup(ctx context.Context, req UpdateLogCleanupRequest) error {
	return c.Post(ctx, "/settings.updateLogCleanup", req, nil)
}

func (c *Client) UpdateWebServerDockerCleanup(ctx context.Context, req UpdateWebServerDockerCleanupRequest) error {
	return c.Post(ctx, "/settings.updateDockerCleanup", req, nil)
}

func (c *Client) UpdateWebServerBuildsConcurrency(ctx context.Context, req UpdateWebServerBuildsConcurrencyRequest) error {
	return c.Post(ctx, "/settings.updateBuildsConcurrency", req, nil)
}
