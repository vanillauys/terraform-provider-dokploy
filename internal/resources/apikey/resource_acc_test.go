// Package apikey_test holds the acceptance tests (external package; acctest
// imports provider, which imports apikey).
package apikey_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/vanillauys/terraform-provider-dokploy/internal/acctest"
	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
)

func checkDestroy(s *terraform.State) error {
	c, err := acctest.ClientFromEnv()
	if err != nil {
		return err
	}
	keys, err := c.ListAPIKeys(context.Background())
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "dokploy_api_key" {
			continue
		}
		for _, k := range keys {
			if k.ID == rs.Primary.ID {
				return fmt.Errorf("api key %s still exists", rs.Primary.ID)
			}
		}
	}
	return nil
}

// checkKeyWorks proves the generated key authenticates: a client built
// from it must read the active organization.
func checkKeyWorks(s *terraform.State) error {
	rs := s.RootModule().Resources["dokploy_api_key.test"]
	key := rs.Primary.Attributes["key"]
	if !strings.HasPrefix(key, "acc") {
		return fmt.Errorf("key %q does not start with the prefix", key[:3])
	}
	c, err := acctest.ClientWithKey(key)
	if err != nil {
		return err
	}
	if _, err := c.GetActiveOrganization(context.Background()); err != nil {
		return fmt.Errorf("the new key cannot authenticate: %w", err)
	}
	return nil
}

func config(name, extra string) string {
	return fmt.Sprintf(`
resource "dokploy_api_key" "test" {
  name   = %q
  prefix = "acc"
%s
}
`, name, extra)
}

func TestAccAPIKey_lifecycle(t *testing.T) {
	name := acctest.RandomName("key")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: config(name, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("dokploy_api_key.test", "rate_limit_enabled", "false"),
					resource.TestCheckNoResourceAttr("dokploy_api_key.test", "expires_at"),
					resource.TestCheckResourceAttrSet("dokploy_api_key.test", "created_at"),
					checkKeyWorks,
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				// An expiry and a rename: both replace the key.
				Config: config(name+"-renamed", "  expires_in = 86400"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("dokploy_api_key.test", "expires_at"),
					checkKeyWorks,
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction("dokploy_api_key.test", plancheck.ResourceActionReplace)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

// TestAccAPIKey_access proves the limits with the key itself, not only with
// the stored record. The custom key creates and deletes a project, after
// which Dokploy adds the project id to the stored resource lists: the plan
// must stay empty, because a difference would replace the key.
func TestAccAPIKey_access(t *testing.T) {
	name := acctest.RandomName("key-access")
	const addr = "dokploy_api_key.test"
	project := fmt.Sprintf("\nresource \"dokploy_project\" \"test\" {\n  name = %q\n}\n", name)
	createProject := func(s *terraform.State) error {
		c, err := acctest.ClientWithKey(s.RootModule().Resources[addr].Primary.Attributes["key"])
		if err != nil {
			return err
		}
		p, err := c.CreateProject(context.Background(), client.CreateProjectRequest{Name: name + "-by-key"})
		if err != nil {
			return err
		}
		return c.DeleteProject(context.Background(), p.ProjectID)
	}
	stored := func(assert func(*client.APIKeyAccess) bool) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			c, err := acctest.ClientFromEnv()
			if err != nil {
				return err
			}
			keys, err := c.ListAPIKeys(context.Background())
			if err != nil {
				return err
			}
			for _, k := range keys {
				if k.ID == s.RootModule().Resources[addr].Primary.ID {
					if !assert(k.Access) {
						return fmt.Errorf("stored access = %+v", k.Access)
					}
					return nil
				}
			}
			return fmt.Errorf("the key is not on the server")
		}
	}
	replaced := resource.ConfigPlanChecks{
		PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionReplace)},
		PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkDestroy,
		Steps: []resource.TestStep{
			{
				Config:      config(name, "  access = {\n    type         = \"readOnly\"\n    capabilities = { can_create_projects = true }\n  }"),
				ExpectError: regexp.MustCompile("Capabilities on a read-only key"),
			},
			{
				Config: config(name, "  access = { type = \"readOnly\" }") + project,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "access.type", "readOnly"),
					checkKeyWorks,
					stored(func(a *client.APIKeyAccess) bool { return a != nil && a.Type == "readOnly" && a.Resources == nil }),
					func(s *terraform.State) error {
						if err := createProject(s); err == nil {
							return errors.New("a read-only key created a project")
						}
						return nil
					},
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: config(name, `
  access = {
    type = "custom"
    capabilities = {
      can_create_projects = true
      can_delete_projects = true
    }
    resources = {
      accessed_projects = [dokploy_project.test.id]
    }
  }`) + project,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "access.capabilities.can_create_projects", "true"),
					resource.TestCheckResourceAttr(addr, "access.capabilities.can_create_services", "false"),
					resource.TestCheckResourceAttr(addr, "access.resources.accessed_projects.#", "1"),
					resource.TestCheckResourceAttr(addr, "access.resources.accessed_services.#", "0"),
					checkKeyWorks,
					createProject,
					stored(func(a *client.APIKeyAccess) bool {
						return a != nil && a.Type == "custom" && a.Capabilities.CanCreateProjects && !a.Capabilities.CanCreateServices &&
							a.Resources != nil && len(a.Resources.AccessedProjects) == 2 && len(a.Resources.AccessedServices) == 0
					}),
				),
				ConfigPlanChecks: replaced,
			},
			{
				Config: config(name, "") + project,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(addr, "access.type"),
					createProject,
					stored(func(a *client.APIKeyAccess) bool { return a == nil }),
				),
				ConfigPlanChecks: replaced,
			},
		},
	})
}

// A v1.15.0 state has no access key. A difference on it would replace the key.
func TestAccAPIKey_upgradeFromV1_15(t *testing.T) {
	acctest.SkipWithoutTerraformRegistry(t)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:     func() { acctest.PreCheck(t) },
		CheckDestroy: checkDestroy,
		Steps:        acctest.UpgradeSteps("1.15.0", config(acctest.RandomName("key-up"), "")),
	})
}
