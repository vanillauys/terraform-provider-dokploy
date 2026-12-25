// Package previewdeployment_test holds the acceptance tests (external
// package: acctest imports provider, which imports previewdeployment).
package previewdeployment_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/vanillauys/terraform-provider-dokploy/internal/acctest"
	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
)

const res = "dokploy_preview_deployment.test"

func checkDestroy(s *terraform.State) error {
	c, err := acctest.ClientFromEnv()
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "dokploy_preview_deployment" {
			continue
		}
		if _, err := c.GetPreviewDeployment(context.Background(), rs.Primary.ID); !errors.Is(err, client.ErrNotFound) {
			return fmt.Errorf("preview deployment %s still exists (err = %v)", rs.Primary.ID, err)
		}
	}
	return nil
}

// config renders a project, an application with the given source that never
// deploys itself, and the previews.
func config(name, source, previews string) string {
	return fmt.Sprintf(`
resource "dokploy_project" "test" {
  name = %[1]q
}

resource "dokploy_application" "test" {
  name             = %[1]q
  environment_id   = dokploy_project.test.production_environment_id
  deploy_on_change = false
%[2]s
}
%[3]s`, name, source, previews)
}

func preview(label, body string) string {
	return fmt.Sprintf(`
resource "dokploy_preview_deployment" %q {
  application_id = dokploy_application.test.id
%s
}
`, label, body)
}

const dockerSource = `  docker = { image = "traefik/whoami:v1.10" }`

func TestAccPreviewDeployment_tag(t *testing.T) {
	name := acctest.RandomName("preview")
	v10 := preview("test", `  tag = "v1.10"`)
	expect := func(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
		return resource.ConfigPlanChecks{
			PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(res, action)},
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		}
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkDestroy,
		Steps: []resource.TestStep{
			{
				Config:           config(name, dockerSource, v10),
				ConfigPlanChecks: expect(plancheck.ResourceActionCreate),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "tag", "v1.10"),
					resource.TestCheckNoResourceAttr(res, "branch"),
					resource.TestCheckResourceAttr(res, "status", "done"),
					resource.TestMatchResourceAttr(res, "url", regexp.MustCompile(`^http://preview-.+`)),
					resource.TestMatchResourceAttr(res, "app_name", regexp.MustCompile(`^preview-`)),
					resource.TestCheckResourceAttrSet(res, "created_at"),
				),
			},
			{ResourceName: res, ImportState: true, ImportStateVerify: true},
			// The server returns the existing preview for a second create.
			{
				Config:      config(name, dockerSource, v10+preview("copy", `  tag = "v1.10"`)),
				ExpectError: regexp.MustCompile(`already has preview`),
			},
			{
				Config:           config(name, dockerSource, preview("test", "  tag = \"v1.10\"\n  deployment_timeout = \"5m\"")),
				ConfigPlanChecks: expect(plancheck.ResourceActionUpdate),
			},
			{
				Config:           config(name, dockerSource, v10),
				ConfigPlanChecks: expect(plancheck.ResourceActionUpdate),
				Check:            resource.TestCheckResourceAttr(res, "deployment_timeout", "15m"),
			},
			{
				Config:           config(name, dockerSource, preview("test", `  tag = "v1.9"`)),
				ConfigPlanChecks: expect(plancheck.ResourceActionReplace),
				Check:            resource.TestCheckResourceAttr(res, "tag", "v1.9"),
			},
		},
	})
}

// A failed deploy keeps the preview in the state as tainted, and the next
// apply replaces it.
func TestAccPreviewDeployment_failedDeploy(t *testing.T) {
	name := acctest.RandomName("preview-bad")
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkDestroy,
		Steps: []resource.TestStep{
			{
				Config:      config(name, dockerSource, preview("test", `  tag = "no-such-tag"`)),
				ExpectError: regexp.MustCompile(`finished with status "error"`),
			},
			{
				Config: config(name, dockerSource, preview("test", `  tag = "v1.10"`)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(res, plancheck.ResourceActionReplace)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.TestCheckResourceAttr(res, "status", "done"),
			},
		},
	})
}

func TestAccPreviewDeployment_branch(t *testing.T) {
	const source = `
  git = {
    url    = "https://github.com/octocat/Hello-World.git"
    branch = "master"
  }
  build = { type = "static" }`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: config(acctest.RandomName("preview-git"), source, preview("test", `  branch = "test"`)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "branch", "test"),
					resource.TestCheckNoResourceAttr(res, "tag"),
					resource.TestCheckResourceAttr(res, "status", "done"),
				),
			},
			{ResourceName: res, ImportState: true, ImportStateVerify: true},
		},
	})
}

func TestAccPreviewDeployment_needsOneSource(t *testing.T) {
	name := acctest.RandomName("preview-src")
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      config(name, dockerSource, preview("test", "  tag    = \"v1.10\"\n  branch = \"main\"")),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
			{
				Config:      config(name, dockerSource, preview("test", "")),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
		},
	})
}
