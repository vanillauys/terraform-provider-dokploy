// Package schedule_test holds the acceptance tests (external package:
// acctest imports provider, which imports schedule).
package schedule_test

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

func checkScheduleDestroy(s *terraform.State) error {
	c, err := acctest.ClientFromEnv()
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "dokploy_schedule" {
			continue
		}
		if _, err := c.GetSchedule(context.Background(), rs.Primary.ID); !errors.Is(err, client.ErrNotFound) {
			return fmt.Errorf("schedule %s still exists (err = %v)", rs.Primary.ID, err)
		}
	}
	return nil
}

func checkScheduleServer(name string, assert func(*client.Schedule) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[name]
		if !ok {
			return fmt.Errorf("%s not in state", name)
		}
		c, err := acctest.ClientFromEnv()
		if err != nil {
			return err
		}
		sc, err := c.GetSchedule(context.Background(), rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("reading schedule %s: %w", rs.Primary.ID, err)
		}
		return assert(sc)
	}
}

func TestAccSchedule_onAnApplication(t *testing.T) {
	name := acctest.RandomName("sched")
	cfg := func(cron, extra string) string {
		return fmt.Sprintf(`
resource "dokploy_project" "test" {
  name = %q
}

resource "dokploy_application" "test" {
  name             = %q
  environment_id   = dokploy_project.test.environments[0].id
  docker           = { image = "traefik/whoami:v1.10" }
  deploy_on_change = false
}

resource "dokploy_schedule" "test" {
  name            = %q
  schedule_type   = "application"
  service_id      = dokploy_application.test.id
  cron_expression = %q
  command         = "echo hello"
  %s
}
`, name+"-proj", name, name, cron, extra)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkScheduleDestroy,
		Steps: []resource.TestStep{
			{
				Config: cfg("0 3 * * *", `description = "nightly"
  timezone    = "Africa/Johannesburg"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("dokploy_schedule.test", "cron_expression", "0 3 * * *"),
					// Dokploy v0.32.0 never returns the description.
					resource.TestCheckResourceAttr("dokploy_schedule.test", "description", "nightly"),
					// Both Optional+Computed defaults must land concretely.
					resource.TestCheckResourceAttr("dokploy_schedule.test", "shell_type", "bash"),
					resource.TestCheckResourceAttr("dokploy_schedule.test", "enabled", "true"),
					resource.TestCheckResourceAttrPair(
						"dokploy_schedule.test", "service_id", "dokploy_application.test", "id"),
					checkScheduleServer("dokploy_schedule.test", func(s *client.Schedule) error {
						if s.ScheduleType != "application" {
							return fmt.Errorf("server scheduleType = %q", s.ScheduleType)
						}
						if s.ApplicationID == nil {
							return errors.New("server applicationId is null on an application schedule")
						}
						if s.ComposeID != nil || s.ServerID != nil {
							return fmt.Errorf("server has a second parent set: composeId=%v serverId=%v",
								s.ComposeID, s.ServerID)
						}
						if s.Enabled == nil || !*s.Enabled {
							return fmt.Errorf("server enabled = %v, want true", s.Enabled)
						}
						if s.Timezone == nil || *s.Timezone != "Africa/Johannesburg" {
							return fmt.Errorf("server timezone = %v", s.Timezone)
						}
						return nil
					}),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				// In-place update, and every optional attribute removed: the
				// plain-Optional ones must revert to null server-side, the
				// Optional+Computed ones to their defaults.
				Config: cfg("0 4 * * *", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("dokploy_schedule.test", "cron_expression", "0 4 * * *"),
					resource.TestCheckNoResourceAttr("dokploy_schedule.test", "description"),
					resource.TestCheckNoResourceAttr("dokploy_schedule.test", "timezone"),
					resource.TestCheckResourceAttr("dokploy_schedule.test", "enabled", "true"),
					checkScheduleServer("dokploy_schedule.test", func(s *client.Schedule) error {
						if s.CronExpression != "0 4 * * *" {
							return fmt.Errorf("server cron = %q", s.CronExpression)
						}
						if s.Description != nil && *s.Description != "" {
							return fmt.Errorf("server description = %q, want cleared", *s.Description)
						}
						if s.Timezone != nil && *s.Timezone != "" {
							return fmt.Errorf("server timezone = %q, want cleared", *s.Timezone)
						}
						return nil
					}),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				ResourceName:      "dokploy_schedule.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// dokploy-server schedules have no parent service. This is the case the
// per-type validator exists for, and the one flatten() must report as a null
// service_id rather than an empty string.
func TestAccSchedule_onTheDokployHost(t *testing.T) {
	name := acctest.RandomName("sched-host")
	cfg := func(body string) string {
		return fmt.Sprintf(`
resource "dokploy_schedule" "host" {
  name            = %q
  schedule_type   = "dokploy-server"
  cron_expression = "0 8 * * 1"
  shell_type      = "sh"
%s
}
`, name, body)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkScheduleDestroy,
		Steps: []resource.TestStep{
			{
				Config:      cfg("  command = \"df -h /\""),
				ExpectError: regexp.MustCompile("`script` is required"),
			},
			{
				Config: cfg("  command = \"df -h /\"\n  script  = \"df -h /\""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("dokploy_schedule.host", "schedule_type", "dokploy-server"),
					resource.TestCheckNoResourceAttr("dokploy_schedule.host", "service_id"),
					resource.TestCheckResourceAttr("dokploy_schedule.host", "shell_type", "sh"),
					checkScheduleServer("dokploy_schedule.host", func(s *client.Schedule) error {
						if s.ApplicationID != nil || s.ComposeID != nil || s.ServerID != nil {
							return fmt.Errorf("a dokploy-server schedule must have no parent, got "+
								"applicationId=%v composeId=%v serverId=%v",
								s.ApplicationID, s.ComposeID, s.ServerID)
						}
						return nil
					}),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				// Dokploy ignores the command of a host schedule, so the
				// configuration can drop it.
				Config: cfg("  script = \"df -h /\""),
				Check:  resource.TestCheckNoResourceAttr("dokploy_schedule.host", "command"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				ResourceName:      "dokploy_schedule.host",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// A container job needs a command, and a compose job also needs the service
// name. The provider rejects both in the plan.
func TestAccSchedule_rejectsIncompleteTargetsAtPlanTime(t *testing.T) {
	step := func(body, message string) resource.TestStep {
		return resource.TestStep{
			Config: fmt.Sprintf(`
resource "dokploy_schedule" "nope" {
  name            = "nope"
  service_id      = "no-such-service"
  cron_expression = "0 8 * * 1"
%s
}
`, body),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(message),
		}
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		Steps: []resource.TestStep{
			step("  schedule_type = \"application\"", "`command` is required"),
			step("  schedule_type = \"compose\"\n  command = \"ls\"", "`service_name` is required"),
		},
	})
}

// TestAccSchedule_onADatabase covers a database target (Dokploy v0.32.1):
// the shell defaults to sh, a configured bash wins, and its removal goes
// back to sh.
func TestAccSchedule_onADatabase(t *testing.T) {
	name := acctest.RandomName("sched-db")
	step := func(extra, wantShell string) resource.TestStep {
		return resource.TestStep{
			Config: fmt.Sprintf(`
resource "dokploy_project" "test" {
  name = %q
}

resource "dokploy_redis" "test" {
  name              = %q
  environment_id    = dokploy_project.test.production_environment_id
  database_password = "acceptance-only"
  deploy_on_change  = false
}

resource "dokploy_schedule" "test" {
  name            = %q
  schedule_type   = "redis"
  service_id      = dokploy_redis.test.id
  cron_expression = "0 3 * * *"
  command         = "redis-cli ping"
  %s
}

data "dokploy_schedule" "test" {
  service_id    = dokploy_redis.test.id
  schedule_type = "redis"
  name          = dokploy_schedule.test.name
}
`, name+"-proj", name, name, extra),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("dokploy_schedule.test", "shell_type", wantShell),
				resource.TestCheckResourceAttrPair("data.dokploy_schedule.test", "id", "dokploy_schedule.test", "id"),
				resource.TestCheckResourceAttrPair("data.dokploy_schedule.test", "service_id", "dokploy_redis.test", "id"),
				checkScheduleServer("dokploy_schedule.test", func(s *client.Schedule) error {
					if s.RedisID == nil || s.ShellType != wantShell {
						return fmt.Errorf("server redisId = %v, shellType = %q, want an id and %q", s.RedisID, s.ShellType, wantShell)
					}
					return nil
				}),
			),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
		}
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkScheduleDestroy,
		Steps: []resource.TestStep{
			step("", "sh"),
			step(`shell_type = "bash"`, "bash"),
			step("", "sh"),
			{
				ResourceName:      "dokploy_schedule.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// The shell_type default moved from the schema into a plan modifier after
// v1.17.0. A state from that release must plan no change.
func TestAccSchedule_upgradeFromV1_17(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:     func() { acctest.PreCheck(t) },
		CheckDestroy: checkScheduleDestroy,
		Steps: acctest.UpgradeSteps("1.17.0", fmt.Sprintf(`
resource "dokploy_schedule" "host" {
  name            = %q
  schedule_type   = "dokploy-server"
  cron_expression = "0 8 * * 1"
  command         = "df -h /"
  script          = "df -h /"
}
`, acctest.RandomName("sched-up"))),
	})
}
