package database_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"

	"github.com/vanillauys/terraform-provider-dokploy/internal/acctest"
	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
)

// TestAccDatabase_assignedTo covers the Dokploy v0.31.9 assignment on the
// five engines, which share one implementation: a create with assigned_to
// calls project.reassign after the create, the data sources report the
// value, and a removal keeps the server value with an empty plan.
func TestAccDatabase_assignedTo(t *testing.T) {
	name := acctest.RandomName("db-assign")
	engines := []struct {
		kind, body string
		get        func(c *client.Client, id string) (*string, error)
	}{
		{"postgres", `database_name = "acc"
  database_user     = "acc"
  database_password = "acc-password-1"`, func(c *client.Client, id string) (*string, error) {
			s, err := c.GetPostgres(context.Background(), id)
			if err != nil {
				return nil, err
			}
			return s.AssignedTo, nil
		}},
		{"mysql", `database_name = "acc"
  database_user          = "acc"
  database_password      = "acc-password-1"
  database_root_password = "acc-root-password-1"`, func(c *client.Client, id string) (*string, error) {
			s, err := c.GetMysql(context.Background(), id)
			if err != nil {
				return nil, err
			}
			return s.AssignedTo, nil
		}},
		{"mariadb", `database_name = "acc"
  database_user          = "acc"
  database_password      = "acc-password-1"
  database_root_password = "acc-root-password-1"`, func(c *client.Client, id string) (*string, error) {
			s, err := c.GetMariadb(context.Background(), id)
			if err != nil {
				return nil, err
			}
			return s.AssignedTo, nil
		}},
		{"mongo", `database_user = "acc"
  database_password = "acc-password-1"`, func(c *client.Client, id string) (*string, error) {
			s, err := c.GetMongo(context.Background(), id)
			if err != nil {
				return nil, err
			}
			return s.AssignedTo, nil
		}},
		{"redis", `database_password = "acc-password-1"`, func(c *client.Client, id string) (*string, error) {
			s, err := c.GetRedis(context.Background(), id)
			if err != nil {
				return nil, err
			}
			return s.AssignedTo, nil
		}},
	}
	config := func(assignment string) string {
		cfg := acctest.AssigneeConfig(name) + fmt.Sprintf(`
resource "dokploy_project" "test" {
  name = %q
}
`, name)
		for _, e := range engines {
			cfg += fmt.Sprintf(`
resource "dokploy_%[1]s" "test" {
  name             = "%[2]s-%[1]s"
  environment_id   = dokploy_project.test.production_environment_id
  deploy_on_change = false
  %[3]s
%[4]s
}

data "dokploy_%[1]s" "test" {
  id = dokploy_%[1]s.test.id
}
`, e.kind, name, e.body, assignment)
		}
		return cfg
	}
	var assigned, kept []resource.TestCheckFunc
	for _, e := range engines {
		addr := "dokploy_" + e.kind + ".test"
		check := acctest.CheckServerAssignee(addr, e.get)
		assigned = append(assigned,
			resource.TestCheckResourceAttrPair(addr, "assigned_to", "dokploy_user.assignee", "id"),
			resource.TestCheckResourceAttrPair("data."+addr, "assigned_to", "dokploy_user.assignee", "id"),
			check)
		kept = append(kept, check)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config("  assigned_to      = dokploy_user.assignee.id"),
				Check:  resource.ComposeAggregateTestCheckFunc(assigned...),
			},
			{
				Config: config(""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(kept...),
			},
		},
	})
}
