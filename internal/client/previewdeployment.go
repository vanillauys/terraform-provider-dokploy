package client

import (
	"context"
	"net/url"
)

// PreviewDeployment is a copy of an application that runs one branch or one
// image tag on its own domain. Branch is set for a git source, and ImageTag
// for a Docker image. A pull request preview has a PullRequestID.
//
// Probed live (v0.32.0, 2026-12-25). previewStatus is "idle" while the deploy
// waits in the queue, then "running", then "done" or "error". The domain is
// null only while the server creates the record.
type PreviewDeployment struct {
	PreviewDeploymentID string  `json:"previewDeploymentId"`
	ApplicationID       string  `json:"applicationId"`
	Branch              *string `json:"branch"`
	ImageTag            *string `json:"imageTag"`
	PullRequestID       *string `json:"pullRequestId"`
	PreviewStatus       string  `json:"previewStatus"`
	AppName             string  `json:"appName"`
	CreatedAt           string  `json:"createdAt"`
	Domain              *Domain `json:"domain"`
	// Deployments is newest first. Only previewDeployment.all returns it.
	Deployments []Deployment `json:"deployments"`
}

// CreatePreviewDeploymentRequest carries exactly one of Branch and Tag. Both
// reject null, so an empty one stays off the body.
type CreatePreviewDeploymentRequest struct {
	ApplicationID string `json:"applicationId"`
	Branch        string `json:"branch,omitempty"`
	Tag           string `json:"tag,omitempty"`
}

// CreatePreviewDeployment returns the id of the preview and queues its first
// deploy. For a branch or tag that already has a preview, the server returns
// the id of that preview and deploys it again.
func (c *Client) CreatePreviewDeployment(ctx context.Context, req CreatePreviewDeploymentRequest) (string, error) {
	var created struct {
		PreviewDeploymentID string `json:"previewDeploymentId"`
	}
	if err := c.Post(ctx, "/previewDeployment.create", req, &created); err != nil {
		return "", err
	}
	return created.PreviewDeploymentID, nil
}

func (c *Client) GetPreviewDeployment(ctx context.Context, id string) (*PreviewDeployment, error) {
	var p PreviewDeployment
	if err := c.Get(ctx, "/previewDeployment.one", url.Values{"previewDeploymentId": {id}}, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (c *Client) ListPreviewDeployments(ctx context.Context, applicationID string) ([]PreviewDeployment, error) {
	var ps []PreviewDeployment
	if err := c.Get(ctx, "/previewDeployment.all", url.Values{"applicationId": {applicationID}}, &ps); err != nil {
		return nil, err
	}
	return ps, nil
}

func (c *Client) DeletePreviewDeployment(ctx context.Context, id string) error {
	return c.Post(ctx, "/previewDeployment.delete", map[string]string{"previewDeploymentId": id}, nil)
}
