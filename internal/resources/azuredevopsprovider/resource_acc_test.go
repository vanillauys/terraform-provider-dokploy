// Package azuredevopsprovider_test holds the acceptance tests (external
// package; acctest imports provider, which imports azuredevopsprovider).
package azuredevopsprovider_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/vanillauys/terraform-provider-dokploy/internal/acctest"
	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
)

const addr = "dokploy_azure_devops_provider.test"

func checkDestroy(s *terraform.State) error {
	c, err := acctest.ClientFromEnv()
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "dokploy_azure_devops_provider" {
			continue
		}
		if _, err := c.GetAzureDevops(context.Background(), rs.Primary.ID); !errors.Is(err, client.ErrNotFound) {
			return fmt.Errorf("azure devops provider %s still exists (err = %v)", rs.Primary.ID, err)
		}
	}
	return nil
}

func checkServer(name, url string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[addr]
		if !ok {
			return fmt.Errorf("%s not found in state", addr)
		}
		c, err := acctest.ClientFromEnv()
		if err != nil {
			return err
		}
		p, err := c.GetAzureDevops(context.Background(), rs.Primary.ID)
		if err != nil {
			return err
		}
		if p.GitProvider.Name != name || p.OrganizationURL != url || p.GitProvider.ProviderType != "azure-devops" {
			return fmt.Errorf("server = %q %q %q, want %q %q azure-devops", p.GitProvider.Name, p.OrganizationURL, p.GitProvider.ProviderType, name, url)
		}
		return nil
	}
}

func config(name, url, extra string) string {
	return fmt.Sprintf(`
resource "dokploy_azure_devops_provider" "test" {
  name             = %q
  organization_url = %q
%s
}

data "dokploy_azure_devops_provider" "test" {
  id = dokploy_azure_devops_provider.test.id
}
`, name, url, extra)
}

func TestAccAzureDevopsProvider_lifecycle(t *testing.T) {
	name := acctest.RandomName("azdo")
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: config(name, "https://dev.azure.com/one", `  personal_access_token = "pat-one"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					checkServer(name, "https://dev.azure.com/one"),
					resource.TestCheckResourceAttrSet(addr, "git_provider_id"),
					resource.TestCheckResourceAttrSet(addr, "created_at"),
					resource.TestCheckResourceAttr(addr, "personal_access_token", "pat-one"),
					resource.TestCheckResourceAttrPair("data.dokploy_azure_devops_provider.test", "git_provider_id", addr, "git_provider_id"),
					resource.TestCheckResourceAttr("data.dokploy_azure_devops_provider.test", "organization_url", "https://dev.azure.com/one"),
					resource.TestCheckResourceAttr("data.dokploy_azure_devops_provider.test", "name", name),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: config(name+"-renamed", "https://dev.azure.com/two", `  personal_access_token = "pat-two"`),
				Check:  checkServer(name+"-renamed", "https://dev.azure.com/two"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				// Dokploy never returns the token, so an import cannot
				// restore it.
				ResourceName:            addr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"personal_access_token"},
			},
		},
	})
}

func TestAccAzureDevopsProvider_writeOnlyToken(t *testing.T) {
	name := acctest.RandomName("azdo-wo")
	wo := func(token string, version int) string {
		return fmt.Sprintf("  personal_access_token_wo         = %q\n  personal_access_token_wo_version = %d", token, version)
	}
	noTokenInState := resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckNoResourceAttr(addr, "personal_access_token"),
		resource.TestCheckNoResourceAttr(addr, "personal_access_token_wo"),
	)
	update := resource.ConfigPlanChecks{
		PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
		PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
	}
	resource.ParallelTest(t, resource.TestCase{
		TerraformVersionChecks:   acctest.WriteOnlyVersionChecks(),
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: config(name, "https://dev.azure.com/one", wo("wo-one", 1)),
				Check:  noTokenInState,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config:           config(name+"-renamed", "https://dev.azure.com/one", wo("wo-one", 1)),
				ConfigPlanChecks: update,
				Check:            resource.ComposeAggregateTestCheckFunc(noTokenInState, checkServer(name+"-renamed", "https://dev.azure.com/one")),
			},
			{
				Config:           config(name+"-renamed", "https://dev.azure.com/one", wo("wo-two", 2)),
				ConfigPlanChecks: update,
				Check:            noTokenInState,
			},
		},
	})
}

func TestAccAzureDevopsProvider_share(t *testing.T) {
	name := acctest.RandomName("azdo")
	steps := acctest.GitProviderShareSteps(addr, func(extra string) string {
		return fmt.Sprintf(`
resource "dokploy_azure_devops_provider" "test" {
  name                  = %q
  organization_url      = "https://dev.azure.com/one"
  personal_access_token = "pat"
%s
}
`, name, extra)
	})
	// The last step imports; Dokploy never returns the token.
	steps[len(steps)-1].ImportStateVerifyIgnore = []string{"personal_access_token"}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkDestroy,
		Steps:                    steps,
	})
}
