// Shared acceptance-test helpers for every database engine's *_acc_test.go
// file in this directory (postgres, mysql, and mariadb/mongo/redis to
// follow).
//
// checkPostgresDestroy/getAccPostgres and checkMysqlDestroy/getAccMysql were,
// before this extraction (review round 1 on wave-2 task 5's mysql round),
// character-for-character copies of the same loop — differing only in the
// Terraform resource type string and which *client.Client method probes for
// existence. That was one tolerable duplication at two engines; it was about
// to become a five-way copy once mariadb, mongo and redis each added their
// own *_acc_test.go. checkDestroy/getAccObject below are the one shared
// implementation every engine's acceptance test now calls into, parameterized
// by the Terraform resource type and a getByID probe.
package database_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/vanillauys/terraform-provider-dokploy/internal/acctest"
	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
)

// checkDestroy builds a CheckDestroy func for one database engine:
// resourceType is the Terraform resource type string (e.g.
// "dokploy_mysql"), and getByID probes whether a record still exists,
// returning client.ErrNotFound (via errors.Is) once it's gone. Every
// engine's own checkXDestroy is a one-line call into this.
//
// getByID takes ctx before c (context.Context first, matching every other
// function signature in this codebase, e.g. *client.Client's own methods)
// rather than the reverse originally shipped here. That original order only
// passed golangci-lint because revive (which flags "context.Context should
// be the first parameter of a function") isn't in this repo's v2 default
// linter set — it is still the wrong shape to keep copying into mariadb,
// mongo, redis's own acc test files. Fixed here, first, before task 6 adds
// the third copy.
func checkDestroy(resourceType string, getByID func(ctx context.Context, c *client.Client, id string) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		c, err := acctest.ClientFromEnv()
		if err != nil {
			return err
		}
		for _, rs := range s.RootModule().Resources {
			if rs.Type != resourceType {
				continue
			}
			if err := getByID(context.Background(), c, rs.Primary.ID); !errors.Is(err, client.ErrNotFound) {
				return fmt.Errorf("%s %s still exists (err = %v)", resourceType, rs.Primary.ID, err)
			}
		}
		return nil
	}
}

// getAccObject re-reads a resource directly via the API (spec §7: verify
// server-side truth, not just Terraform's view of state). resourceAddr is
// the Terraform resource address in state (e.g. "dokploy_mysql.test"), and
// getByID is the per-engine client probe (ctx first — see checkDestroy's doc
// comment). Every engine's own getAccX is a one-line call into this.
func getAccObject[T any](s *terraform.State, resourceAddr string, getByID func(ctx context.Context, c *client.Client, id string) (T, error)) (T, error) {
	var zero T
	rs, ok := s.RootModule().Resources[resourceAddr]
	if !ok {
		return zero, fmt.Errorf("%s not found in state", resourceAddr)
	}
	c, err := acctest.ClientFromEnv()
	if err != nil {
		return zero, err
	}
	return getByID(context.Background(), c, rs.Primary.ID)
}

// loginCommands log in to a database over TCP from inside its container. The
// postgres image trusts 127.0.0.1, so that command uses the container address.
var loginCommands = map[string]string{
	"postgres": `PGPASSWORD='%[2]s' psql -h "$(hostname -i | cut -d' ' -f1)" -U %[1]s -d acc -c 'select 1'`,
	"mysql":    `mysql -h127.0.0.1 -u%[1]s -p'%[2]s' -e 'select 1'`,
	"mariadb":  `mariadb -h127.0.0.1 -u%[1]s -p'%[2]s' -e 'select 1'`,
	"mongo":    `mongosh --quiet -u %[1]s -p '%[2]s' --authenticationDatabase admin --eval 'db.runCommand({ping:1}).ok'`,
}

// checkLogin proves that the running database accepts want and rejects old
// (skipped when empty). The record alone proves nothing: an .update stores a
// password that the database does not use. A schedule runs the login inside
// the container, so the check needs only the API. It polls, because the
// database starts for some seconds after a deploy.
func checkLogin(engine, user, want, old string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ctx := context.Background()
		c, err := acctest.ClientFromEnv()
		if err != nil {
			return err
		}
		rs, ok := s.RootModule().Resources["dokploy_"+engine+".test"]
		if !ok {
			return fmt.Errorf("dokploy_%s.test not found in state", engine)
		}
		login := func(password string) (bool, error) {
			disabled := false
			schedule, err := c.CreateSchedule(ctx, client.CreateScheduleRequest{
				Name: "login", CronExpression: "0 0 1 1 *", ShellType: "sh", ScheduleType: engine, Enabled: &disabled,
				Command:        fmt.Sprintf(loginCommands[engine], user, password),
				ScheduleParent: client.ScheduleParentFor(client.ParentRef{Type: engine, ID: rs.Primary.ID}),
			})
			if err != nil {
				return false, err
			}
			defer func() { _ = c.DeleteSchedule(ctx, schedule.ScheduleID) }()
			var run struct {
				Status string `json:"status"`
			}
			// The endpoint answers 200 with status "error" when the command
			// fails, and 500 when no container runs yet.
			err = c.Post(ctx, "/schedule.runManually", map[string]string{"scheduleId": schedule.ScheduleID}, &run)
			return err == nil && run.Status == "done", nil
		}
		// Five passes in a row, because one pass can come from a server that
		// then stops: the temporary server of a first start, or the old
		// container. Dokploy counts the running tasks directly after the
		// service update, so a deploy can be "done" before the swap.
		deadline := time.Now().Add(90 * time.Second)
		for passes := 0; passes < 5; time.Sleep(time.Second) {
			ok, err := login(want)
			if err != nil {
				return err
			}
			if ok {
				passes++
				continue
			}
			passes = 0
			if time.Now().After(deadline) {
				return fmt.Errorf("%s: the database does not accept the password that %s must have", engine, user)
			}
		}
		if old == "" {
			return nil
		}
		if ok, err := login(old); err != nil || ok {
			return fmt.Errorf("%s: the database still accepts the old password of %s (err = %v)", engine, user, err)
		}
		return nil
	}
}

// TestAccDatabase_passwordChange proves that a new database_password reaches
// a database that already has data, also without a deploy. The last step
// changes it while no container runs, as in the swap some seconds after a
// deploy. The write-only tests cover the root password of mysql.
func TestAccDatabase_passwordChange(t *testing.T) {
	for engine, image := range map[string]string{"postgres": "postgres:16-alpine", "mysql": "mysql:8", "mariadb": "mariadb:11", "mongo": "mongo:7"} {
		t.Run(engine, func(t *testing.T) {
			name := acctest.RandomName("pw-" + engine)
			var appName string
			config := func(password, extra string) string {
				if engine != "mongo" {
					extra += "\n  database_name = \"acc\""
				}
				return fmt.Sprintf(`
resource "dokploy_project" "test" {
  name = "%[1]s-proj"
}

resource "dokploy_%[2]s" "test" {
  name              = %[1]q
  environment_id    = dokploy_project.test.production_environment_id
  database_user     = "acc"
  database_password = %[3]q
  docker_image      = %[4]q
%[5]s
}`, name, engine, password, image, extra)
			}
			noDiff := resource.ConfigPlanChecks{PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
			resource.ParallelTest(t, resource.TestCase{
				PreCheck:                 func() { acctest.PreCheck(t) },
				ProtoV6ProviderFactories: acctest.ProviderFactories(),
				Steps: []resource.TestStep{
					{
						Config: config("acc-password-1", ""),
						Check:  checkLogin(engine, "acc", "acc-password-1", ""),
					},
					{
						Config:           config("acc#pass&word*(2)", ""),
						ConfigPlanChecks: noDiff,
						Check: resource.ComposeTestCheckFunc(
							checkLogin(engine, "acc", "acc#pass&word*(2)", "acc-password-1"),
							func(s *terraform.State) error {
								appName = s.RootModule().Resources["dokploy_"+engine+".test"].Primary.Attributes["app_name"]
								return nil
							},
						),
					},
					{
						PreConfig:        func() { acctest.InterruptService(t, appName, 12*time.Second) },
						Config:           config("acc-password-3", "  deploy_on_change = false"),
						ConfigPlanChecks: noDiff,
						Check:            checkLogin(engine, "acc", "acc-password-3", "acc#pass&word*(2)"),
					},
				},
			})
		})
	}
}
