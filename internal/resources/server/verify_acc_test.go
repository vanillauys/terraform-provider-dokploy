package server_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"

	"github.com/vanillauys/terraform-provider-dokploy/internal/acctest"
)

// TestAccServer_verifyConnection uses a real SSH server for the pass steps.
// The check runs after the write, because server.checkConnection takes the id
// of the record. A failed create thus taints the resource, and a failed
// update stores the new values.
func TestAccServer_verifyConnection(t *testing.T) {
	name := acctest.RandomName("srv-v")
	pub, priv := acctest.GenerateSSHKey(t)
	host := acctest.StartRigSSHServer(t, pub)
	config := func(name, host, extra string) string {
		return fmt.Sprintf(`
resource "dokploy_ssh_key" "fixture" {
  name        = %[1]q
  public_key  = %[2]q
  private_key = %[3]q
}

resource "dokploy_server" "test" {
  name       = %[1]q
  ip_address = %[4]q
%[5]s
}
`, name, pub, priv, host, extra)
	}
	const withKey = "  ssh_key_id        = dokploy_ssh_key.fixture.id\n"
	const verify = "  verify_connection = true"
	const addr = "dokploy_server.test"
	failure := regexp.MustCompile("Verifying server connection")
	noDiff := resource.ConfigPlanChecks{PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkServerDestroy,
		Steps: []resource.TestStep{
			{
				Config:      config(name, host, verify),
				ExpectError: regexp.MustCompile("No SSH key available for this server"),
			},
			{
				Config:           config(name, host, withKey+verify),
				Check:            resource.TestCheckResourceAttr(addr, "verify_connection", "true"),
				ConfigPlanChecks: noDiff,
			},
			{
				// 127.0.0.1 is the Dokploy container, which runs no SSH server.
				Config:      config(name, "127.0.0.1", withKey+verify),
				ExpectError: failure,
			},
			{
				Config:           config(name+"-renamed", host, withKey+verify),
				Check:            resource.TestCheckResourceAttr(addr, "name", name+"-renamed"),
				ConfigPlanChecks: noDiff,
			},
			{
				Config:           config(name+"-renamed", host, withKey),
				Check:            resource.TestCheckNoResourceAttr(addr, "verify_connection"),
				ConfigPlanChecks: noDiff,
			},
		},
	})
}
