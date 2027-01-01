// Package compose_test holds the acceptance tests (external package;
// acctest imports provider, which imports compose).
package compose_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/vanillauys/terraform-provider-dokploy/internal/acctest"
	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
)

func checkComposeDestroy(s *terraform.State) error {
	c, err := acctest.ClientFromEnv()
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "dokploy_compose" {
			continue
		}
		if _, err := c.GetCompose(context.Background(), rs.Primary.ID); !errors.Is(err, client.ErrNotFound) {
			return fmt.Errorf("compose %s still exists (err = %v)", rs.Primary.ID, err)
		}
	}
	return nil
}

// getCompose reads the record straight from the API. Every assertion below
// goes through this rather than through Terraform state: comparing two
// pieces of provider-produced state would pass even if both were wrong in
// the same way.
func getCompose(s *terraform.State, addr string) (*client.Compose, error) {
	rs, ok := s.RootModule().Resources[addr]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", addr)
	}
	c, err := acctest.ClientFromEnv()
	if err != nil {
		return nil, err
	}
	return c.GetCompose(context.Background(), rs.Primary.ID)
}

// project builds the scaffolding every case needs.
//
// Note what the deploying fixture does NOT set: `command`. On a compose
// service Dokploy uses it as the literal deploy command in place of
// `docker compose up`, so any placeholder value turns the deploy into an
// error - verified live, v0.29.13, 2026-07-29. It is exercised in the
// non-deploying cases below instead.
func projectConfig(name string) string {
	return fmt.Sprintf(`
resource "dokploy_project" "test" {
  name = %q
}
`, name)
}

func rawConfig(projectName, composeName, body string) string {
	return rawConfigDeploy(projectName, composeName, body, false)
}

// rawConfigDeploy builds a raw-source compose. deploy is false for every case
// except the lifecycle test: that one ends in an import step, and import
// cannot see configuration, so it can only seed deploy_on_change and
// deployment_timeout with their schema defaults (tfutil.ImportDeployDefaults).
// A config that pinned them to non-defaults would make ImportStateVerify fail
// on a difference that is not a bug - which is what an ImportStateVerifyIgnore
// entry would then paper over. Leaving them out instead keeps the sibling
// resources' "no ImportStateVerifyIgnore" rule intact.
func rawConfigDeploy(projectName, composeName, body string, deploy bool) string {
	deployLine := "  deploy_on_change = false\n"
	if deploy {
		deployLine = ""
	}
	return projectConfig(projectName) + fmt.Sprintf(`
resource "dokploy_compose" "test" {
  name           = %q
  environment_id = dokploy_project.test.environments[0].id
%s
  raw = {
    compose_file = %q
  }
%s
}
`, composeName, deployLine, "services:\n  web:\n    image: nginx:alpine\n", body)
}

func TestAccCompose_rawLifecycle(t *testing.T) {
	projectName := acctest.RandomName("compose-proj")
	name := acctest.RandomName("compose")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkComposeDestroy,
		Steps: []resource.TestStep{
			{
				Config: rawConfigDeploy(projectName, name, `
  description  = "the site"
  compose_type = "docker-compose"
  env          = "KEY=value"
`, true),
				Check: func(s *terraform.State) error {
					c, err := getCompose(s, "dokploy_compose.test")
					if err != nil {
						return err
					}
					if c.Name != name {
						return fmt.Errorf("name = %q, want %q", c.Name, name)
					}
					if c.SourceType != "raw" {
						return fmt.Errorf("sourceType = %q, want raw", c.SourceType)
					}
					if c.ComposeType != "docker-compose" {
						return fmt.Errorf("composeType = %q", c.ComposeType)
					}
					if c.Description == nil || *c.Description != "the site" {
						return fmt.Errorf("description = %v", c.Description)
					}
					if c.ComposeFile == "" {
						return errors.New("composeFile is empty; the raw source did not reach the server")
					}
					if c.Env == nil || *c.Env != "KEY=value" {
						return fmt.Errorf("env = %v", c.Env)
					}
					token := s.RootModule().Resources["dokploy_compose.test"].Primary.Attributes["refresh_token"]
					if c.RefreshToken == nil || token == "" || token != *c.RefreshToken {
						return fmt.Errorf("refresh_token = %q, API says %v", token, c.RefreshToken)
					}
					return nil
				},
			},
			{
				// Update every mutable field at once.
				Config: rawConfigDeploy(projectName, name, `
  description  = "renamed"
  env          = "KEY=other"
`, true),
				Check: func(s *terraform.State) error {
					c, err := getCompose(s, "dokploy_compose.test")
					if err != nil {
						return err
					}
					if c.Description == nil || *c.Description != "renamed" {
						return fmt.Errorf("description = %v", c.Description)
					}
					if c.Env == nil || *c.Env != "KEY=other" {
						return fmt.Errorf("env = %v", c.Env)
					}
					return nil
				},
			},
			{
				ResourceName:      "dokploy_compose.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// Every optional attribute must provably revert when dropped from
// configuration. This property was broken on 3 of 3 wave-0 resources and is
// this codebase's house specialty of latent bugs.
//
// command, suffix and compose_path are the interesting ones here: they clear
// to a literal "" server-side rather than to null, so a Read that did not
// collapse "" would leave a diff no apply could settle.
func TestAccCompose_optionalAttributesRevert(t *testing.T) {
	projectName := acctest.RandomName("compose-proj")
	name := acctest.RandomName("compose")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkComposeDestroy,
		Steps: []resource.TestStep{
			{
				Config: rawConfig(projectName, name, `
  description                 = "set"
  command                     = "echo hi"
  suffix                      = "sfx"
  compose_path                = "./custom.yml"
  env                         = "KEY=value"
  auto_deploy                 = false
  trigger_type                = "tag"
  trigger_tags                = ["v*", "!v0*"]
  watch_paths                 = ["src/**"]
  enable_submodules           = true
  randomize                   = true
  pull_images                 = true
`),
				Check: func(s *terraform.State) error {
					c, err := getCompose(s, "dokploy_compose.test")
					if err != nil {
						return err
					}
					if c.PullImages == nil || !*c.PullImages {
						return fmt.Errorf("pullImages = %v, want true", c.PullImages)
					}
					if !slices.Equal(c.TriggerTags, []string{"v*", "!v0*"}) {
						return fmt.Errorf("triggerTags = %v, want the two configured patterns", c.TriggerTags)
					}
					return nil
				},
			},
			{
				// Drop every optional attribute. The plan after apply and
				// refresh must be empty, which is what proves each one
				// actually reverted server-side rather than merely in state.
				Config: rawConfig(projectName, name, ``),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
				Check: func(s *terraform.State) error {
					c, err := getCompose(s, "dokploy_compose.test")
					if err != nil {
						return err
					}
					// The dialect C group clears to "", never null.
					for name, got := range map[string]string{
						"command": c.Command,
						"suffix":  c.Suffix,
					} {
						if got != "" {
							return fmt.Errorf("%s = %q, want \"\" after being dropped from config", name, got)
						}
					}
					// compose_path cannot be cleared - compose.update rejects
					// "" with a minimum-length error - so it reverts to its
					// schema default, which matches the server's own.
					if c.ComposePath != "./docker-compose.yml" {
						return fmt.Errorf("composePath = %q, want the ./docker-compose.yml default it reverts to", c.ComposePath)
					}
					if c.Description != nil && *c.Description != "" {
						return fmt.Errorf("description = %v, want cleared", *c.Description)
					}
					if c.Env != nil && *c.Env != "" {
						return fmt.Errorf("env = %v, want cleared", *c.Env)
					}
					if len(c.WatchPaths) != 0 {
						return fmt.Errorf("watchPaths = %v, want cleared", c.WatchPaths)
					}
					if len(c.TriggerTags) != 0 {
						return fmt.Errorf("triggerTags = %v, want cleared", c.TriggerTags)
					}
					if c.PullImages == nil || *c.PullImages {
						return fmt.Errorf("pullImages = %v, want the false default it reverts to", c.PullImages)
					}
					return nil
				},
			},
		},
	})
}

// TestAccCompose_upgradeFromV0 creates the stack with v0.10.4, the last
// release that modeled isolated_deployment and isolated_deployments_volume,
// with both set to true. It then runs the local build against that state
// without the two attributes. The state upgrader must drop them from the
// version 0 state, and the plan must be empty (D3 and D6 in the Phase 1
// brief). The server keeps the stored true values: compose.update is
// dialect B, an omitted key keeps the stored value, verified live on
// v0.30.5 (2026-09-05).
func TestAccCompose_upgradeFromV0(t *testing.T) {
	projectName := acctest.RandomName("compose-proj")
	name := acctest.RandomName("compose-up")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:     func() { acctest.PreCheck(t) },
		CheckDestroy: checkComposeDestroy,
		Steps: []resource.TestStep{
			{
				ExternalProviders: map[string]resource.ExternalProvider{
					"dokploy": {Source: "vanillauys/dokploy", VersionConstraint: "0.10.4"},
				},
				Config: rawConfig(projectName, name, `
  isolated_deployment         = true
  isolated_deployments_volume = true
`),
				Check: resource.TestCheckResourceAttr("dokploy_compose.test", "isolated_deployment", "true"),
			},
			{
				ProtoV6ProviderFactories: acctest.ProviderFactories(),
				Config:                   rawConfig(projectName, name, ``),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.TestCheckNoResourceAttr("dokploy_compose.test", "isolated_deployment"),
			},
		},
	})
}

// TestAccCompose_upgradeFromV1_10 creates the stack with v1.10.1, the last
// release without pull_images, then runs the local build against that state.
// The plan must be empty: the attribute reads the server's false, which is
// also its default.
func TestAccCompose_upgradeFromV1_10(t *testing.T) {
	projectName := acctest.RandomName("compose-proj")
	name := acctest.RandomName("compose-up")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:     func() { acctest.PreCheck(t) },
		CheckDestroy: checkComposeDestroy,
		Steps: []resource.TestStep{
			{
				ExternalProviders: map[string]resource.ExternalProvider{
					"dokploy": {Source: "vanillauys/dokploy", VersionConstraint: "1.10.1"},
				},
				Config: rawConfig(projectName, name, ``),
			},
			{
				ProtoV6ProviderFactories: acctest.ProviderFactories(),
				Config:                   rawConfig(projectName, name, ``),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.TestCheckResourceAttr("dokploy_compose.test", "pull_images", "false"),
			},
		},
	})
}

// Switching source mode must CLEAR the previous mode's columns. Compose keeps
// stale source columns otherwise - the same corrupt shape mount, backup and
// schedule can all reach - and flatten's discriminator defence would then be
// the only thing between a retarget and a two-source record.
//
// This is the acceptance-level proof of model_test.go's
// TestExpandUpdateClearsTheUnusedSourceColumns, asserted against a direct API
// read.
func TestAccCompose_sourceSwitchClearsOldColumns(t *testing.T) {
	projectName := acctest.RandomName("compose-proj")
	name := acctest.RandomName("compose")

	gitCfg := projectConfig(projectName) + fmt.Sprintf(`
resource "dokploy_compose" "test" {
  name             = %q
  environment_id   = dokploy_project.test.environments[0].id
  deploy_on_change = false

  git = {
    url    = "https://github.com/acme/site.git"
    branch = "main"
  }
}
`, name)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkComposeDestroy,
		Steps: []resource.TestStep{
			{
				Config: gitCfg,
				Check: func(s *terraform.State) error {
					c, err := getCompose(s, "dokploy_compose.test")
					if err != nil {
						return err
					}
					if c.SourceType != "git" {
						return fmt.Errorf("sourceType = %q, want git", c.SourceType)
					}
					if c.CustomGitURL == nil || *c.CustomGitURL != "https://github.com/acme/site.git" {
						return fmt.Errorf("customGitUrl = %v", c.CustomGitURL)
					}
					return nil
				},
			},
			{
				Config: rawConfig(projectName, name, ``),
				Check: func(s *terraform.State) error {
					c, err := getCompose(s, "dokploy_compose.test")
					if err != nil {
						return err
					}
					if c.SourceType != "raw" {
						return fmt.Errorf("sourceType = %q, want raw", c.SourceType)
					}
					for name, got := range map[string]*string{
						"customGitUrl":    c.CustomGitURL,
						"customGitBranch": c.CustomGitBranch,
					} {
						if got != nil && *got != "" {
							return fmt.Errorf("%s = %q, want cleared after switching to the raw source", name, *got)
						}
					}
					return nil
				},
			},
		},
	})
}

// TestAccCompose_v030Fields covers create_env_file, icon and
// service_networks, the three v0.30.0 additions from this task
// (internal/client/doc.go's "compose createEnvFile" and "serviceNetworks
// and icon on compose.update" sections). service_networks needs a real
// network id, so this test calls acctest.CreateNetwork directly - the same
// reason TestAccApplication_networkAttachment gates on TF_ACC before
// resource.Test's Steps start.
//
// The compose file is raw-source with one service, "web": the rig never
// deploys it (deploy_on_change = false), so the compose YAML only has to be
// well-formed, and service_networks.service_name only has to name a real key
// in it.
func TestAccCompose_v030Fields(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	acctest.PreCheck(t)
	projectName := acctest.RandomName("compose-proj")
	name := acctest.RandomName("compose")
	netName := acctest.RandomName("net")
	networkID := acctest.CreateNetwork(t, netName)
	t.Cleanup(func() { acctest.DeleteNetwork(t, networkID) })

	withFields := rawConfig(projectName, name, fmt.Sprintf(`
  create_env_file = false
  icon             = "https://example.com/cloud.svg"

  service_networks = [
    {
      service_name = "web"
      network_ids  = [%q]
    },
  ]
`, networkID))

	withoutFields := rawConfig(projectName, name, ``)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkComposeDestroy,
		Steps: []resource.TestStep{
			{
				Config: withFields,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("dokploy_compose.test", "create_env_file", "false"),
					resource.TestCheckResourceAttr("dokploy_compose.test", "icon", "https://example.com/cloud.svg"),
					resource.TestCheckResourceAttr("dokploy_compose.test", "service_networks.#", "1"),
					func(s *terraform.State) error {
						c, err := getCompose(s, "dokploy_compose.test")
						if err != nil {
							return err
						}
						if c.CreateEnvFile {
							return errors.New("server createEnvFile = true, want false")
						}
						if c.Icon == nil || *c.Icon != "https://example.com/cloud.svg" {
							return fmt.Errorf("server icon = %v, want https://example.com/cloud.svg", c.Icon)
						}
						if len(c.ServiceNetworks) != 1 {
							return fmt.Errorf("server serviceNetworks = %v, want one entry", c.ServiceNetworks)
						}
						sn := c.ServiceNetworks[0]
						if sn.ServiceName != "web" {
							return fmt.Errorf("serviceName = %q, want web", sn.ServiceName)
						}
						if len(sn.NetworkIDs) != 1 || sn.NetworkIDs[0] != networkID {
							return fmt.Errorf("networkIds = %v, want [%s]", sn.NetworkIDs, networkID)
						}
						return nil
					},
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				// Removed from config: create_env_file must revert to its
				// schema default (true), and icon/service_networks must
				// converge to null - matching doc.go's recorded shape for an
				// explicit clear (null, never [] or "").
				Config: withoutFields,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("dokploy_compose.test", "create_env_file", "true"),
					resource.TestCheckNoResourceAttr("dokploy_compose.test", "icon"),
					resource.TestCheckNoResourceAttr("dokploy_compose.test", "service_networks"),
					func(s *terraform.State) error {
						c, err := getCompose(s, "dokploy_compose.test")
						if err != nil {
							return err
						}
						if !c.CreateEnvFile {
							return errors.New("server createEnvFile = false, want true after reverting to the default")
						}
						if c.Icon != nil && *c.Icon != "" {
							return fmt.Errorf("server icon = %v, want cleared", *c.Icon)
						}
						if len(c.ServiceNetworks) != 0 {
							return fmt.Errorf("server serviceNetworks = %v, want cleared", c.ServiceNetworks)
						}
						return nil
					},
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

// TestAccCompose_v0319Fields covers the two Dokploy v0.31.9 additions:
//
//   - service_networks.attach_dokploy_network, in an entry without
//     network_ids, which v1.14.0 made optional for this case.
//   - assigned_to: a create with the attribute reassigns after the create,
//     the data source reports the value, and a removal keeps the server
//     value with an empty plan.
//
// The removal of attach_dokploy_network reverts it to false.
func TestAccCompose_v0319Fields(t *testing.T) {
	projectName := acctest.RandomName("compose-proj")
	name := acctest.RandomName("compose")
	config := func(body string) string {
		return acctest.AssigneeConfig(name) + rawConfig(projectName, name, body) + `
data "dokploy_compose" "test" {
  id = dokploy_compose.test.id
}`
	}
	attach := func(value string) string {
		return fmt.Sprintf(`
  service_networks = [
    {
      service_name           = "web"
      attach_dokploy_network = %s
    },
  ]
`, value)
	}
	composeAssignee := func(c *client.Client, id string) (*string, error) {
		co, err := c.GetCompose(context.Background(), id)
		if err != nil {
			return nil, err
		}
		return co.AssignedTo, nil
	}
	serverAttach := func(want bool) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			c, err := getCompose(s, "dokploy_compose.test")
			if err != nil {
				return err
			}
			if len(c.ServiceNetworks) != 1 {
				return fmt.Errorf("server serviceNetworks = %v, want one entry", c.ServiceNetworks)
			}
			sn := c.ServiceNetworks[0]
			if sn.AttachDokployNetwork != want || sn.DetachDokployNetwork || len(sn.NetworkIDs) != 0 {
				return fmt.Errorf("server serviceNetworks[0] = %+v, want attach %v, no detach, no networks", sn, want)
			}
			return nil
		}
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkComposeDestroy,
		Steps: []resource.TestStep{
			{
				Config: config(attach("true") + "  assigned_to = dokploy_user.assignee.id\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("dokploy_compose.test", "service_networks.0.attach_dokploy_network", "true"),
					resource.TestCheckNoResourceAttr("dokploy_compose.test", "service_networks.0.network_ids"),
					serverAttach(true),
					resource.TestCheckResourceAttrPair("dokploy_compose.test", "assigned_to", "dokploy_user.assignee", "id"),
					resource.TestCheckResourceAttrPair("data.dokploy_compose.test", "assigned_to", "dokploy_user.assignee", "id"),
					acctest.CheckServerAssignee("dokploy_compose.test", composeAssignee),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: config(`
  service_networks = [
    {
      service_name = "web"
    },
  ]
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("dokploy_compose.test", "service_networks.0.attach_dokploy_network"),
					serverAttach(false),
					acctest.CheckServerAssignee("dokploy_compose.test", composeAssignee),
				),
			},
		},
	})
}

// v1.14.0 adds attach_dokploy_network to service_networks and assigned_to.
// A v1.13.0 state with a service network entry must plan no change.
func TestAccCompose_upgradeFromV1_13(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	acctest.PreCheck(t)
	projectName := acctest.RandomName("compose-proj")
	name := acctest.RandomName("compose")
	netName := acctest.RandomName("net")
	networkID := acctest.CreateNetwork(t, netName)
	t.Cleanup(func() { acctest.DeleteNetwork(t, networkID) })
	cfg := rawConfig(projectName, name, fmt.Sprintf(`
  service_networks = [
    {
      service_name = "web"
      network_ids  = [%q]
    },
  ]
`, networkID))
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:     func() { acctest.PreCheck(t) },
		CheckDestroy: checkComposeDestroy,
		Steps: []resource.TestStep{
			{
				ExternalProviders: map[string]resource.ExternalProvider{
					"dokploy": {Source: "vanillauys/dokploy", VersionConstraint: "1.13.0"},
				},
				Config: cfg,
			},
			{
				ProtoV6ProviderFactories: acctest.ProviderFactories(),
				Config:                   cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("dokploy_compose.test", "service_networks.0.attach_dokploy_network"),
					resource.TestCheckResourceAttrPair("dokploy_compose.test", "assigned_to", "dokploy_project.test", "assigned_to"),
				),
			},
		},
	})
}

// Exactly one source block is required. Neither zero nor two may plan.
func TestAccCompose_requiresExactlyOneSource(t *testing.T) {
	projectName := acctest.RandomName("compose-proj")
	name := acctest.RandomName("compose")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: projectConfig(projectName) + fmt.Sprintf(`
resource "dokploy_compose" "none" {
  name           = %q
  environment_id = dokploy_project.test.environments[0].id
}
`, name),
				ExpectError: regexp.MustCompile(`Exactly one of these attributes must be configured`),
			},
		},
	})
}

// TestAccCompose_forgeSources moves one compose across the gitlab,
// bitbucket and gitea sources with deploy_on_change = false. compose.update
// is dialect B, so every source column is sent on every call; each step
// asserts the server's sourceType and the columns of the block in use.
func TestAccCompose_forgeSources(t *testing.T) {
	name := acctest.RandomName("compose-forge")
	base := projectConfig(name) + fmt.Sprintf(`
resource "dokploy_gitlab_provider" "gl" {
  name           = %[1]q
  application_id = "oauth-app"
  secret         = "s"
}

resource "dokploy_bitbucket_provider" "bb" {
  name         = %[1]q
  username     = "bbuser"
  app_password = "p"
}

resource "dokploy_gitea_provider" "gt" {
  name          = %[1]q
  gitea_url     = "https://gitea.example.com"
  client_id     = "cid"
  client_secret = "s"
}

resource "dokploy_azure_devops_provider" "az" {
  name                  = %[1]q
  organization_url      = "https://dev.azure.com/example"
  personal_access_token = "pat"
}
`, name)
	compose := func(source string) string {
		return base + fmt.Sprintf(`
resource "dokploy_compose" "test" {
  name             = %q
  environment_id   = dokploy_project.test.environments[0].id
  deploy_on_change = false
%s
}
`, name, source)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkComposeDestroy,
		Steps: []resource.TestStep{
			{
				Config: compose(`
  gitlab = {
    gitlab_id      = dokploy_gitlab_provider.gl.id
    owner          = "group"
    repository     = "stack"
    branch         = "main"
    project_id     = 42
    path_namespace = "group/stack"
  }`),
				Check: func(s *terraform.State) error {
					c, err := getCompose(s, "dokploy_compose.test")
					if err != nil {
						return err
					}
					if c.SourceType != "gitlab" || c.GitlabProjectID == nil || *c.GitlabProjectID != 42 || c.GitlabPathNamespace == nil || *c.GitlabPathNamespace != "group/stack" {
						return fmt.Errorf("server gitlab source = type %q, project %v", c.SourceType, c.GitlabProjectID)
					}
					return nil
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: compose(`
  bitbucket = {
    bitbucket_id    = dokploy_bitbucket_provider.bb.id
    owner           = "workspace"
    repository      = "Stack"
    repository_slug = "stack"
    branch          = "main"
  }`),
				Check: func(s *terraform.State) error {
					c, err := getCompose(s, "dokploy_compose.test")
					if err != nil {
						return err
					}
					if c.SourceType != "bitbucket" || c.BitbucketRepositorySlug == nil || *c.BitbucketRepositorySlug != "stack" {
						return fmt.Errorf("server bitbucket source = type %q, slug %v", c.SourceType, c.BitbucketRepositorySlug)
					}
					// The gitlab columns clear on the switch: every source column
					// is sent on every update.
					if c.GitlabID != nil && *c.GitlabID != "" {
						return fmt.Errorf("gitlabId = %q, want cleared after the switch to bitbucket", *c.GitlabID)
					}
					return nil
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: compose(`
  gitea = {
    gitea_id   = dokploy_gitea_provider.gt.id
    owner      = "org"
    repository = "stack"
    branch     = "main"
  }`),
				Check: func(s *terraform.State) error {
					c, err := getCompose(s, "dokploy_compose.test")
					if err != nil {
						return err
					}
					if c.SourceType != "gitea" || c.GiteaOwner == nil || *c.GiteaOwner != "org" {
						return fmt.Errorf("server gitea source = type %q, owner %v", c.SourceType, c.GiteaOwner)
					}
					return nil
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: compose(`
  azure_devops = {
    azure_devops_id = dokploy_azure_devops_provider.az.id
    project         = "proj"
    repository      = "stack"
    branch          = "main"
  }`),
				Check: func(s *terraform.State) error {
					c, err := getCompose(s, "dokploy_compose.test")
					if err != nil {
						return err
					}
					if c.SourceType != "azure-devops" || c.AzureDevopsProject == nil || *c.AzureDevopsProject != "proj" {
						return fmt.Errorf("server azure-devops source = type %q, project %v", c.SourceType, c.AzureDevopsProject)
					}
					if c.GiteaID != nil {
						return fmt.Errorf("giteaId = %q, want cleared after the switch to azure_devops", *c.GiteaID)
					}
					return nil
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

// TestAccCompose_appNamePrefix covers issue #39 and the v1.1.0 prefix (#41).
// Dokploy appends a random six-character suffix to any appName it receives
// on create and drops appName on update (v0.30.5), so a configured app_name
// can never equal the stored value (step 1). app_name_prefix seeds the part
// before the suffix: name by default (step 2), a configured value after a
// replace (step 4). The validator allows only what cleanAppName stores
// unchanged (step 3), a new display name leaves the app name alone (step 5),
// and an import derives the prefix from the stored app name (step 6).
func TestAccCompose_appNamePrefix(t *testing.T) {
	name := acctest.RandomName("compose-app")
	prefix := name + "-app03-dfw"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkComposeDestroy,
		Steps: []resource.TestStep{
			{
				Config:      rawConfig(name+"-proj", name, fmt.Sprintf("  app_name = %q", name)),
				ExpectError: regexp.MustCompile(`Dokploy generates app_name`),
			},
			{
				Config: rawConfig(name+"-proj", name, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr("dokploy_compose.test", "app_name", acctest.AppNameFor(name)),
					resource.TestCheckResourceAttr("dokploy_compose.test", "app_name_prefix", name),
				),
			},
			{
				Config:      rawConfig(name+"-proj", name, `  app_name_prefix = "Bad Prefix"`),
				ExpectError: regexp.MustCompile(`(?s)must use only\s+lowercase`),
			},
			{
				Config: rawConfig(name+"-proj", name, fmt.Sprintf("  app_name_prefix = %q", prefix)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("dokploy_compose.test", plancheck.ResourceActionReplace)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr("dokploy_compose.test", "app_name", acctest.AppNameFor(prefix)),
					resource.TestCheckResourceAttr("dokploy_compose.test", "app_name_prefix", prefix),
				),
			},
			{
				Config: rawConfig(name+"-proj", name+"-renamed", fmt.Sprintf("  app_name_prefix = %q", prefix)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("dokploy_compose.test", plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("dokploy_compose.test", "name", name+"-renamed"),
					resource.TestMatchResourceAttr("dokploy_compose.test", "app_name", acctest.AppNameFor(prefix)),
				),
			},
			{
				ResourceName:     "dokploy_compose.test",
				ImportState:      true,
				ImportStateCheck: acctest.ImportStateAttr("app_name_prefix", prefix),
			},
		},
	})
}

// fresh_volumes is provider-only: it goes out on compose.deploy and the
// server stores nothing for it. The first step deploys with it set, the
// second drops it (no deploy: the attribute alone starts none), and the
// import seeds the default.
func TestAccCompose_freshVolumes(t *testing.T) {
	projectName := acctest.RandomName("compose-fresh-proj")
	name := acctest.RandomName("compose-fresh")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkComposeDestroy,
		Steps: []resource.TestStep{
			{
				Config: rawConfigDeploy(projectName, name, "  fresh_volumes = true\n", true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("dokploy_compose.test", "fresh_volumes", "true"),
					resource.TestCheckResourceAttr("dokploy_compose.test", "status", "done"),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: rawConfigDeploy(projectName, name, "", true),
				Check:  resource.TestCheckResourceAttr("dokploy_compose.test", "fresh_volumes", "false"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction("dokploy_compose.test", plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				ResourceName:      "dokploy_compose.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// A change of environment_id moves the compose service in place (v1.9.0).
func TestAccCompose_move(t *testing.T) {
	name := acctest.RandomName("move-compose")
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		Steps: acctest.MoveSteps(name, "dokploy_compose.test", func(environmentID string) string {
			return fmt.Sprintf(`
resource "dokploy_compose" "test" {
  name             = %q
  environment_id   = %s
  deploy_on_change = false

  raw = {
    compose_file = "services:\n  web:\n    image: nginx:alpine\n"
  }
}
`, name, environmentID)
		}),
	})
}

// A change of deploy_on_change, deployment_timeout or fresh_volumes alone
// starts no deploy: the deployment count stays the same.
func TestAccCompose_providerOnlyChangeNoDeploy(t *testing.T) {
	projectName := acctest.RandomName("compose-po-proj")
	name := acctest.RandomName("compose-po")
	deployments := func(s *terraform.State) (string, error) {
		c, err := acctest.ClientFromEnv()
		if err != nil {
			return "", err
		}
		ds, err := c.ListDeployments(context.Background(), "compose", s.RootModule().Resources["dokploy_compose.test"].Primary.ID)
		return fmt.Sprint(len(ds)), err
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		CheckDestroy:             checkComposeDestroy,
		Steps: acctest.ProviderOnlySteps("dokploy_compose.test",
			func(extra string) string { return rawConfigDeploy(projectName, name, extra, true) },
			deployments,
			"  deployment_timeout = \"20m\"\n",
			"  fresh_volumes = true\n",
			"  deploy_on_change = false\n",
			// Not provider-only, but the container does not see it.
			"  description = \"only on the record\"\n",
		),
	})
}

// The deletion policy is provider-only: changing or removing it must not
// produce a deployment. Import seeds the historical true default.
func TestAccCompose_deleteVolumesPolicy(t *testing.T) {
	projectName := acctest.RandomName("retention-proj")
	name := acctest.RandomName("retention")
	var initialDeployments int
	checkDeployments := func(capture bool) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			rs, ok := s.RootModule().Resources["dokploy_compose.test"]
			if !ok {
				return fmt.Errorf("compose missing from state")
			}
			c, err := acctest.ClientFromEnv()
			if err != nil {
				return err
			}
			var records []map[string]any
			if err := c.Get(context.Background(), "/deployment.allByCompose", url.Values{"composeId": {rs.Primary.ID}}, &records); err != nil {
				return err
			}
			if capture {
				initialDeployments = len(records)
				if initialDeployments == 0 {
					return fmt.Errorf("expected initial deployment")
				}
				return nil
			}
			if len(records) != initialDeployments {
				return fmt.Errorf("policy change deployed: before=%d after=%d", initialDeployments, len(records))
			}
			return nil
		}
	}
	defaults := rawConfigDeploy(projectName, name, "", true)
	retain := rawConfigDeploy(projectName, name, "  delete_volumes = false", true)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() { acctest.PreCheck(t) }, ProtoV6ProviderFactories: acctest.ProviderFactories(), CheckDestroy: checkComposeDestroy,
		Steps: []resource.TestStep{
			{Config: defaults, Check: resource.ComposeTestCheckFunc(resource.TestCheckResourceAttr("dokploy_compose.test", "delete_volumes", "true"), checkDeployments(true))},
			{ResourceName: "dokploy_compose.test", ImportState: true, ImportStateVerify: true},
			{Config: retain, Check: resource.ComposeTestCheckFunc(resource.TestCheckResourceAttr("dokploy_compose.test", "delete_volumes", "false"), checkDeployments(false))},
			{Config: retain, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{Config: defaults, Check: resource.ComposeTestCheckFunc(resource.TestCheckResourceAttr("dokploy_compose.test", "delete_volumes", "true"), checkDeployments(false))},
			{Config: defaults, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
		},
	})
}
