// Package signinrequirement_test holds the acceptance tests (external
// package: acctest imports provider, which imports signinrequirement).
package signinrequirement_test

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/vanillauys/terraform-provider-dokploy/internal/acctest"
)

const res = "dokploy_organization_sign_in_requirement.test"

func config(requirement string) string {
	return fmt.Sprintf(`
resource "dokploy_organization_sign_in_requirement" "test" {
  requirement = %q
}

data "dokploy_organization" "current" {
  depends_on = [dokploy_organization_sign_in_requirement.test]
}
`, requirement)
}

func checkServer(want string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		c, err := acctest.ClientFromEnv()
		if err != nil {
			return err
		}
		o, err := c.GetActiveOrganization(context.Background())
		if err != nil {
			return err
		}
		if o.SignInRequirement != want {
			return fmt.Errorf("server sign-in requirement = %q, want %q", o.SignInRequirement, want)
		}
		return nil
	}
}

func emptyPlan() resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{
		PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
	}
}

// The owner of the rig organization has a password and no TOTP, so Dokploy
// refuses two_factor until the test sets the two-factor flag in the
// database. Dokploy always refuses passkey from an API key.
func TestAccOrganizationSignInRequirement_lifecycle(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkServer("none"),
		Steps: []resource.TestStep{
			{
				Config: config("none"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(res, "id"),
					resource.TestCheckResourceAttr(res, "requirement", "none"),
					resource.TestCheckResourceAttrPair(res, "id", "data.dokploy_organization.current", "id"),
					resource.TestCheckResourceAttr("data.dokploy_organization.current", "sign_in_requirement", "none"),
					checkServer("none"),
				),
				ConfigPlanChecks: emptyPlan(),
			},
			{
				Config:      config("two_factor"),
				ExpectError: regexp.MustCompile(`Enable two-factor authentication`),
			},
			{
				Config:      config("passkey"),
				ExpectError: regexp.MustCompile(`Sign in with a passkey`),
			},
			{
				PreConfig: func() {
					if err := acctest.SetTwoFactor(true); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() {
						if err := acctest.SetTwoFactor(false); err != nil {
							t.Errorf("clearing the two-factor flag: %v", err)
						}
					})
				},
				Config: config("two_factor"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "requirement", "two_factor"),
					checkServer("two_factor"),
					resource.TestCheckResourceAttr("data.dokploy_organization.current", "sign_in_requirement", "two_factor"),
				),
				ConfigPlanChecks: emptyPlan(),
			},
			{
				ResourceName:      res,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:  res,
				ImportState:   true,
				ImportStateId: "not-the-active-organization",
				ExpectError:   regexp.MustCompile(`Cannot import non-existent remote object`),
			},
		},
	})
}
