package client

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// previewJSON has the shape that previewDeployment.one returned live
// (v0.32.0, 2026-12-25), without the domain keys that the client ignores.
const previewJSON = `{"previewDeploymentId":"pv1","branch":null,"imageTag":"v1.10","pullRequestId":null,"pullRequestNumber":null,"pullRequestURL":null,"pullRequestTitle":null,"pullRequestCommentId":null,"previewStatus":"done","appName":"preview-w-abc","applicationId":"app1","domainId":"d1","createdAt":"2026-12-25T07:11:53.450Z","domain":{"domainId":"d1","host":"preview-w-abc.sslip.io","https":true,"domainType":"preview"},"deployments":[{"deploymentId":"dep1","status":"done","createdAt":"2026-12-25T07:11:53.500Z"}]}`

func TestPreviewDeploymentEndpoints(t *testing.T) {
	srv := testRoutes(t,
		route{Method: http.MethodPost, Path: "/api/previewDeployment.create", Status: 200, Body: `{"previewDeploymentId":"pv1","url":"https://preview-w-abc.sslip.io"}`},
		route{Method: http.MethodGet, Path: "/api/previewDeployment.one", Status: 200, Body: previewJSON},
		route{Method: http.MethodGet, Path: "/api/previewDeployment.all", Status: 200, Body: "[" + previewJSON + "]"},
		route{Method: http.MethodPost, Path: "/api/previewDeployment.delete", Status: 200, Body: "true"},
	)
	defer srv.Close()
	c := testClient(t, srv)
	ctx := context.Background()

	if id, err := c.CreatePreviewDeployment(ctx, CreatePreviewDeploymentRequest{ApplicationID: "app1", Tag: "v1.10"}); err != nil || id != "pv1" {
		t.Errorf("CreatePreviewDeployment = %q, %v", id, err)
	}
	p, err := c.GetPreviewDeployment(ctx, "pv1")
	if err != nil {
		t.Fatalf("GetPreviewDeployment: %v", err)
	}
	if p.PreviewDeploymentID != "pv1" || p.ApplicationID != "app1" || p.Branch != nil || p.ImageTag == nil || *p.ImageTag != "v1.10" ||
		p.PullRequestID != nil || p.PreviewStatus != "done" || p.AppName != "preview-w-abc" || p.CreatedAt != "2026-12-25T07:11:53.450Z" ||
		p.Domain == nil || p.Domain.Host != "preview-w-abc.sslip.io" || !p.Domain.HTTPS {
		t.Errorf("preview = %+v", p)
	}
	list, err := c.ListPreviewDeployments(ctx, "app1")
	if err != nil || len(list) != 1 || len(list[0].Deployments) != 1 || list[0].Deployments[0].DeploymentID != "dep1" {
		t.Errorf("ListPreviewDeployments = %+v, %v", list, err)
	}
	if err := c.DeletePreviewDeployment(ctx, "pv1"); err != nil {
		t.Errorf("DeletePreviewDeployment: %v", err)
	}
}

// The server rejects null and "" for the source that does not apply.
func TestCreatePreviewDeploymentRequestOmitsTheOtherSource(t *testing.T) {
	b, err := json.Marshal(CreatePreviewDeploymentRequest{ApplicationID: "app1", Branch: "main"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"applicationId":"app1","branch":"main"}`; got != want {
		t.Errorf("body = %s, want %s", got, want)
	}
}
