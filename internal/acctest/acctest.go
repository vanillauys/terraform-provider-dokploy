// Package acctest holds shared helpers for acceptance tests.
// Tests require a disposable Dokploy instance:
//
//	./acceptance/up.sh && eval "$(./acceptance/bootstrap.sh)" && make testacc
package acctest

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	sdkacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"golang.org/x/crypto/ssh"

	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
	"github.com/vanillauys/terraform-provider-dokploy/internal/provider"
)

func PreCheck(t *testing.T) {
	t.Helper()
	for _, v := range []string{"DOKPLOY_ENDPOINT", "DOKPLOY_API_KEY"} {
		if os.Getenv(v) == "" {
			t.Fatalf("%s must be set for acceptance tests (run acceptance/up.sh, then eval \"$(acceptance/bootstrap.sh)\")", v)
		}
	}
}

// UpgradeSteps applies config with a released provider version, then plans it
// with the local build. The plan must be empty.
func UpgradeSteps(version, config string) []resource.TestStep {
	return []resource.TestStep{
		{
			ExternalProviders: map[string]resource.ExternalProvider{
				"dokploy": {Source: "vanillauys/dokploy", VersionConstraint: version},
			},
			Config: config,
		},
		{
			ProtoV6ProviderFactories: ProviderFactories(),
			Config:                   config,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
		},
	}
}

// WriteOnlyVersionChecks skips a test whose configuration sets a write-only
// attribute (a `<name>_wo` companion) on a CLI older than Terraform 1.11,
// the first version with write-only attributes. The README states the
// same minimum.
func WriteOnlyVersionChecks() []tfversion.TerraformVersionCheck {
	return []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_11_0)}
}

func ProviderFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"dokploy": providerserver.NewProtocol6WithError(provider.New("acctest")()),
	}
}

// ClientFromEnv builds a direct API client for existence/destroy checks.
func ClientFromEnv() (*client.Client, error) {
	endpoint, apiKey := os.Getenv("DOKPLOY_ENDPOINT"), os.Getenv("DOKPLOY_API_KEY")
	if endpoint == "" || apiKey == "" {
		return nil, fmt.Errorf("DOKPLOY_ENDPOINT and DOKPLOY_API_KEY must be set")
	}
	return client.New(endpoint, apiKey, false, "acctest")
}

// RandomName returns prefix-XXXXXXXX for collision-free test resources.
func RandomName(prefix string) string {
	return fmt.Sprintf("%s-%s", prefix, sdkacctest.RandStringFromCharSet(8, sdkacctest.CharSetAlphaNum))
}

// CreateNetwork creates a rig network through the real client and returns
// its id. It replaces the raw x-api-key HTTP helpers that four test
// packages copied while the client had no network methods (the wave-6b
// cleanup those copies were annotated for).
//
// Driver and EnableIPv4 are set explicitly to the server's own bare-create
// defaults ("bridge" and true - internal/client/doc.go, "wave 6b network
// probes"). client.CreateNetworkRequest.Driver carries no `omitempty`, so a
// zero-value request marshals an explicit "driver":"" rather than omitting
// the key - and the live rig 400s that ("Invalid option: expected one of
// \"bridge\"|\"overlay\""), confirmed against the acceptance rig on
// 2026-08-20. Only omitting the key lets the server apply its own default,
// which is what the raw HTTP helper this replaces did by sending a bare
// {"name": name}. Setting the two fields here keeps CreateNetwork's
// behavior identical to that helper's.
func CreateNetwork(t *testing.T, name string) string {
	t.Helper()
	c, err := ClientFromEnv()
	if err != nil {
		t.Fatalf("building client: %v", err)
	}
	n, err := c.CreateNetwork(context.Background(), client.CreateNetworkRequest{
		Name:       name,
		Driver:     "bridge",
		EnableIPv4: true,
	})
	if err != nil {
		t.Fatalf("creating network %q: %v", name, err)
	}
	return n.NetworkID
}

// DeleteNetwork removes a network created with CreateNetwork.
func DeleteNetwork(t *testing.T, id string) {
	t.Helper()
	c, err := ClientFromEnv()
	if err != nil {
		t.Fatalf("building client: %v", err)
	}
	if err := c.DeleteNetwork(context.Background(), id); err != nil {
		t.Fatalf("deleting network %s: %v", id, err)
	}
}

// rigContainer returns the acceptance rig's own container name, matching
// acceptance/up.sh's DOKPLOY_ACC_CONTAINER fallback.
func rigContainer() string {
	if name := os.Getenv("DOKPLOY_ACC_CONTAINER"); name != "" {
		return name
	}
	return "dokploy-acc"
}

// rigExists reports whether the acceptance rig's own dind sandbox container
// is running. Locally (./acceptance/up.sh) it always is. In CI
// (.github/workflows/acceptance-suite.yml) Dokploy installs straight onto
// the runner's host docker, so there is no dokploy-acc container to check
// for.
func rigExists(rig string) bool {
	return exec.Command("docker", "inspect", rig).Run() == nil
}

// rigDocker builds a docker command against the right daemon for the
// detected topology. With inRig true it prepends `exec <rig> docker`, so the
// command runs inside the acceptance rig's own dind sandbox. With inRig
// false it runs the same docker subcommand directly against the caller's
// own daemon, which is the host docker CI installs Dokploy onto.
func rigDocker(rig string, inRig bool, args ...string) *exec.Cmd {
	if inRig {
		return exec.Command("docker", append([]string{"exec", rig, "docker"}, args...)...)
	}
	return exec.Command("docker", args...)
}

// ServiceMode returns the JSON of the swarm service mode of the service
// that has the given app name, for example {"Replicated":{"Replicas":2}}. It
// reads the swarm of the rig, so it shows what Docker runs, not what
// Dokploy stores.
func ServiceMode(appName string) (string, error) {
	inRig := rigExists(rigContainer())
	out, err := rigDocker(rigContainer(), inRig, "service", "inspect", "--format", "{{json .Spec.Mode}}", appName).Output()
	return strings.TrimSpace(string(out)), err
}

// InterruptService stops the only task of a swarm service, and starts it
// again after the given time, in the background. Dokploy does not see it: the
// status of the service stays "done".
func InterruptService(t *testing.T, appName string, downtime time.Duration) {
	t.Helper()
	inRig := rigExists(rigContainer())
	scale := func(replicas string) error {
		out, err := rigDocker(rigContainer(), inRig, "service", "scale", "--detach", appName+"="+replicas).CombinedOutput()
		if err != nil {
			return fmt.Errorf("scaling %s to %s: %w: %s", appName, replicas, err, out)
		}
		return nil
	}
	if err := scale("0"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		out, err := rigDocker(rigContainer(), inRig, "ps", "-q", "--filter", "label=com.docker.swarm.service.name="+appName).Output()
		if err != nil {
			t.Fatalf("listing the containers of %s: %v", appName, err)
		}
		if len(out) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the container of %s did not stop", appName)
		}
	}
	restarted := make(chan error, 1)
	time.AfterFunc(downtime, func() { restarted <- scale("1") })
	t.Cleanup(func() {
		if err := <-restarted; err != nil {
			t.Error(err)
		}
	})
}

// StoredRegistryPassword reads the password of a registry from the Dokploy
// database of the rig. Since v0.31.6 no API read path returns it.
func StoredRegistryPassword(registryID string) (string, error) {
	query := fmt.Sprintf(`SELECT password FROM registry WHERE "registryId" = '%s'`, strings.ReplaceAll(registryID, "'", "''"))
	out, err := rigSQL(query)
	if err != nil {
		return "", fmt.Errorf("querying the registry password: %w", err)
	}
	return strings.TrimSuffix(out, "\n"), nil
}

// rigSQL runs one SQL statement on the Dokploy database of the rig and
// returns its unaligned output.
func rigSQL(query string) (string, error) {
	rig := rigContainer()
	inRig := rigExists(rig)
	ps, err := rigDocker(rig, inRig, "ps", "-q", "-f", "name=dokploy-postgres").Output()
	if err != nil {
		return "", fmt.Errorf("finding the dokploy-postgres container: %w", err)
	}
	ids := strings.Fields(string(ps))
	if len(ids) == 0 {
		return "", fmt.Errorf("no dokploy-postgres container is running")
	}
	out, err := rigDocker(rig, inRig, "exec", ids[0], "psql", "-U", "dokploy", "-d", "dokploy", "-tAc", query).Output()
	return string(out), err
}

// SetTwoFactor sets the two-factor flag of the user that owns the active
// organization of the API key, in the Dokploy database of the rig. No API
// call can turn on two-factor authentication without a TOTP code.
func SetTwoFactor(enabled bool) error {
	c, err := ClientFromEnv()
	if err != nil {
		return err
	}
	o, err := c.GetActiveOrganization(context.Background())
	if err != nil {
		return err
	}
	query := fmt.Sprintf(`UPDATE "user" SET two_factor_enabled = %t WHERE id = '%s'`, enabled, strings.ReplaceAll(o.OwnerID, "'", "''"))
	if _, err := rigSQL(query); err != nil {
		return fmt.Errorf("setting two_factor_enabled: %w", err)
	}
	return nil
}

// SeedGithubProvider stores a GitHub provider row in the Dokploy database of
// the rig and returns its github_id. A real one needs a GitHub App and a
// browser. The row satisfies the foreign key of a github source; a deploy
// from it cannot clone.
func SeedGithubProvider(t *testing.T) string {
	t.Helper()
	c, err := ClientFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	o, err := c.GetActiveOrganization(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	id := RandomName("acc-github")
	query := fmt.Sprintf(`WITH p AS (
		INSERT INTO git_provider ("gitProviderId", name, "providerType", "createdAt", "organizationId", "userId")
		VALUES ('%[1]s', '%[1]s', 'github', now()::text, '%[2]s', '%[3]s') RETURNING "gitProviderId")
		INSERT INTO github ("githubId", "gitProviderId") SELECT '%[1]s', "gitProviderId" FROM p`, id, o.ID, o.OwnerID)
	if _, err := rigSQL(query); err != nil {
		t.Fatalf("seeding a GitHub provider: %v", err)
	}
	t.Cleanup(func() {
		if _, err := rigSQL(fmt.Sprintf(`DELETE FROM git_provider WHERE "gitProviderId" = '%s'`, id)); err != nil {
			t.Logf("removing the GitHub provider %s: %v", id, err)
		}
	})
	return id
}

// StartRigVault starts a disposable OpenBao dev-mode container as a sibling
// of the acceptance rig, joined to dokploy-network, and returns the address
// vaultProvider.testConnection can reach it at plus its root token. It
// works in two topologies:
//
//   - Local dind rig (./acceptance/up.sh): the container starts inside the
//     rig's own dind sandbox, one docker exec away - the recipe wave 6c's
//     task 1 probed live (wave-6c task-1 report, "Step 2: dev vault, gate
//     B"). The sandbox answers "http://acc-vault-<suffix>:8200" directly on
//     the first try, with no `--network host` / 127.0.0.1 fallback needed.
//   - CI host docker (.github/workflows/acceptance-suite.yml, shared by
//     acceptance.yml on pull requests and nightly.yml): the workflow
//     installs Dokploy directly on the runner instead of inside a dind
//     container, so there is no dokploy-acc container to exec into.
//     Exec'ing into it anyway used to fail every CI run with "Error
//     response from daemon: No such container: dokploy-acc". This
//     topology runs the same docker commands directly against the
//     runner's own daemon instead.
//
// Both topologies return the same URL shape and token, because Dokploy's
// install creates dokploy-network and resolves the sibling container by
// name on both the dind daemon and the host daemon.
//
// t.Cleanup removes the container; the rig container itself (dokploy-acc)
// is never touched, matching the wave-6c rule to leave it running.
func StartRigVault(t *testing.T) (url, token string) {
	t.Helper()
	rig := rigContainer()
	inRig := rigExists(rig)
	suffix := sdkacctest.RandStringFromCharSet(8, sdkacctest.CharSetAlphaNum)
	name := "acc-vault-" + suffix
	token = "acc-root-token-" + suffix

	run := rigDocker(rig, inRig, "run", "-d", "--name", name,
		"--network", "dokploy-network",
		"-e", "BAO_DEV_ROOT_TOKEN_ID="+token,
		"-e", "BAO_DEV_LISTEN_ADDRESS=0.0.0.0:8200",
		"openbao/openbao:latest",
	)
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("starting rig vault container %s: %v\n%s", name, err, out)
	}
	t.Cleanup(func() {
		rm := rigDocker(rig, inRig, "rm", "-f", name)
		if out, err := rm.CombinedOutput(); err != nil {
			t.Logf("removing rig vault container %s: %v\n%s", name, err, out)
		}
	})

	// OpenBao's dev-mode server is usually ready within a second or two;
	// poll `bao status` through the sibling container rather than assume a
	// fixed sleep is enough. `bao status` exits 0 once unsealed.
	deadline := time.Now().Add(30 * time.Second)
	for {
		status := rigDocker(rig, inRig, "exec",
			"-e", "BAO_ADDR=http://127.0.0.1:8200", "-e", "BAO_TOKEN="+token,
			name, "bao", "status")
		if err := status.Run(); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("rig vault container %s did not become ready within 30s", name)
		}
		time.Sleep(time.Second)
	}

	return fmt.Sprintf("http://%s:8200", name), token
}

// GenerateSSHKey makes an ed25519 key pair in the OpenSSH format.
// sshKey.create validates the private key format, so a placeholder string
// is rejected. The pair comes from Go, not from sshKey.generate: Dokploy
// v0.31.9 returns HTTP 500 on that endpoint ("Cannot read properties of
// undefined (reading 'generateKeyPairSync')").
func GenerateSSHKey(t *testing.T) (publicKey, privateKey string) {
	t.Helper()
	// The tests call this before resource.Test, so it must skip on its own
	// when the acceptance flag is unset; resource.Test's own skip runs later.
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC is not set; acceptance tests are skipped")
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub))), string(pem.EncodeToMemory(block))
}

// StartRigSSHServer starts a disposable SSH server on dokploy-network that
// lets root in with publicKey, and returns its host name for the ip_address
// of a dokploy_server. The two topologies of StartRigVault apply.
func StartRigSSHServer(t *testing.T, publicKey string) string {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC is not set; acceptance tests are skipped")
	}
	rig := rigContainer()
	inRig := rigExists(rig)
	name := "acc-ssh-" + sdkacctest.RandStringFromCharSet(8, sdkacctest.CharSetAlphaNum)
	run := rigDocker(rig, inRig, "run", "-d", "--name", name,
		"--network", "dokploy-network", "-e", "PUBLIC_KEY="+publicKey,
		"alpine:3", "sh", "-c",
		`apk add --no-cache openssh-server && ssh-keygen -A && install -d -m 700 /root/.ssh &&
echo "$PUBLIC_KEY" > /root/.ssh/authorized_keys && chmod 600 /root/.ssh/authorized_keys && exec /usr/sbin/sshd -D -e`,
	)
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("starting rig SSH container %s: %v\n%s", name, err, out)
	}
	t.Cleanup(func() {
		rm := rigDocker(rig, inRig, "rm", "-f", name)
		if out, err := rm.CombinedOutput(); err != nil {
			t.Logf("removing rig SSH container %s: %v\n%s", name, err, out)
		}
	})
	deadline := time.Now().Add(60 * time.Second)
	for {
		// sshd -e logs this line to stderr when it accepts connections.
		out, _ := rigDocker(rig, inRig, "logs", name).CombinedOutput()
		if strings.Contains(string(out), "Server listening on") {
			return name
		}
		if time.Now().After(deadline) {
			t.Fatalf("rig SSH container %s did not become ready within 60s\n%s", name, out)
		}
		time.Sleep(time.Second)
	}
}

// AssigneeConfig is a member account that the assigned_to tests (Dokploy
// v0.31.9) assign items to: dokploy_user.assignee.
func AssigneeConfig(name string) string {
	return fmt.Sprintf(`
resource "dokploy_user" "assignee" {
  email    = "%s@example.com"
  password = "Acceptance-0nly-pass"
  role     = "member"
}
`, name)
}

// CheckServerAssignee compares the server assignee of resourceName, which
// get reads by the resource id, with the id of dokploy_user.assignee.
func CheckServerAssignee(resourceName string, get func(c *client.Client, id string) (*string, error)) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("%s not in state", resourceName)
		}
		user, ok := s.RootModule().Resources["dokploy_user.assignee"]
		if !ok {
			return fmt.Errorf("dokploy_user.assignee not in state")
		}
		c, err := ClientFromEnv()
		if err != nil {
			return err
		}
		got, err := get(c, rs.Primary.ID)
		if err != nil {
			return err
		}
		if got == nil || *got != user.Primary.ID {
			return fmt.Errorf("server assignedTo of %s = %v, want %s", resourceName, got, user.Primary.ID)
		}
		return nil
	}
}

// StartRigRegistry starts a disposable registry:2 container, published on
// the loopback of the Docker daemon that Dokploy uses, and returns the
// `localhost:<port>` address that registry.create accepts.
//
// registry.create runs `docker login` before it stores the record, and the
// daemon performs that login: it resolves names with the host resolver, not
// with Docker's embedded DNS, so a sibling container's name does not resolve
// (probed live, 2026-09-05). A port on the daemon's loopback is reachable
// and, being 127.0.0.0/8, is an insecure registry by default, so plain HTTP
// works. The same two topologies as StartRigVault apply: inside the dind rig
// locally, on the runner's own daemon in CI. registry:2 without an auth
// backend accepts any login, so the tests use placeholder credentials.
func StartRigRegistry(t *testing.T) string {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC is not set; acceptance tests are skipped")
	}
	rig := rigContainer()
	inRig := rigExists(rig)
	suffix := sdkacctest.RandStringFromCharSet(8, sdkacctest.CharSetAlphaNum)
	name := "acc-registry-" + suffix
	port := sdkacctest.RandIntRange(15000, 25000)

	run := rigDocker(rig, inRig, "run", "-d", "--name", name,
		"-p", fmt.Sprintf("127.0.0.1:%d:5000", port),
		"registry:2",
	)
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("starting rig registry container %s: %v\n%s", name, err, out)
	}
	t.Cleanup(func() {
		rm := rigDocker(rig, inRig, "rm", "-f", name)
		if out, err := rm.CombinedOutput(); err != nil {
			t.Logf("removing rig registry container %s: %v\n%s", name, err, out)
		}
	})

	// The registry answers within a second; the image carries no shell, so
	// the readiness check is the container state plus a short grace period.
	deadline := time.Now().Add(30 * time.Second)
	for {
		state := rigDocker(rig, inRig, "inspect", "-f", "{{.State.Running}}", name)
		if out, err := state.Output(); err == nil && string(bytes.TrimSpace(out)) == "true" {
			time.Sleep(2 * time.Second)
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("rig registry container %s did not start within 30s", name)
		}
		time.Sleep(time.Second)
	}
	return fmt.Sprintf("localhost:%d", port)
}

// ClientWithKey builds a client for the rig with another API key, so that a
// test can prove a key that Terraform created authenticates.
func ClientWithKey(apiKey string) (*client.Client, error) {
	endpoint := os.Getenv("DOKPLOY_ENDPOINT")
	if endpoint == "" {
		return nil, fmt.Errorf("DOKPLOY_ENDPOINT must be set")
	}
	return client.New(endpoint, apiKey, false, "acctest")
}

// AppNameFor matches the app name that Dokploy builds from prefix at create:
// the prefix, "-", and six lowercase characters (buildAppName, v0.30.5).
func AppNameFor(prefix string) *regexp.Regexp {
	return regexp.MustCompile(`^` + regexp.QuoteMeta(prefix) + `-[a-z0-9]{6}$`)
}

// ImportStateAttr checks one attribute of the single imported instance. Use
// it instead of ImportStateVerify when the config pins a provider-only
// attribute (deploy_on_change) that an import can only seed with its default.
func ImportStateAttr(name, want string) resource.ImportStateCheckFunc {
	return func(states []*terraform.InstanceState) error {
		if len(states) != 1 {
			return fmt.Errorf("expected 1 imported instance, got %d", len(states))
		}
		if got := states[0].Attributes[name]; got != want {
			return fmt.Errorf("imported %s = %q, want %q", name, got, want)
		}
		return nil
	}
}

// GitProviderShareSteps are the shared_with_organization steps of the
// GitLab, Bitbucket, and Gitea providers. config renders the resource with
// extra attribute lines. The attribute is Optional+Computed without a
// default, so a removal keeps the server value; the steps prove that, the
// write in both directions, and a clean import.
func GitProviderShareSteps(addr string, config func(extra string) string) []resource.TestStep {
	emptyPlan := resource.ConfigPlanChecks{PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
	return []resource.TestStep{
		{
			Config:           config("  shared_with_organization = true"),
			ConfigPlanChecks: emptyPlan,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(addr, "shared_with_organization", "true"),
				checkGitProviderShared(addr, true),
			),
		},
		{
			Config:           config(""),
			ConfigPlanChecks: emptyPlan,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(addr, "shared_with_organization", "true"),
				checkGitProviderShared(addr, true),
			),
		},
		{
			Config:           config("  shared_with_organization = false"),
			ConfigPlanChecks: emptyPlan,
			Check:            checkGitProviderShared(addr, false),
		},
		{
			ResourceName:      addr,
			ImportState:       true,
			ImportStateVerify: true,
		},
	}
}

// checkGitProviderShared reads the flag through gitProvider.getAll, the list
// that holds the generic record of every type.
func checkGitProviderShared(addr string, want bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[addr]
		if !ok {
			return fmt.Errorf("%s not in state", addr)
		}
		c, err := ClientFromEnv()
		if err != nil {
			return err
		}
		all, err := c.ListGitProviders(context.Background())
		if err != nil {
			return err
		}
		id := rs.Primary.Attributes["git_provider_id"]
		for _, p := range all {
			if p.GitProviderID == id {
				if p.SharedWithOrganization != want {
					return fmt.Errorf("server sharedWithOrganization = %v, want %v", p.SharedWithOrganization, want)
				}
				return nil
			}
		}
		return fmt.Errorf("git provider %s not on the server", id)
	}
}

// MoveSteps prove that a change of environment_id moves a service in
// place. service renders the resource block at addr with the given
// environment_id expression. The steps create the service in the default
// environment of a new project, then move it to a second environment: the
// plan must update, never replace, and the next plan must be empty.
func MoveSteps(name, addr string, service func(environmentID string) string) []resource.TestStep {
	config := func(environmentID string) string {
		return fmt.Sprintf(`
resource "dokploy_project" "test" {
  name = %q
}

resource "dokploy_environment" "second" {
  project_id = dokploy_project.test.id
  name       = "second"
}
`, name) + service(environmentID)
	}
	return []resource.TestStep{
		{
			// The second environment is created in this same step, so list
			// position is not a stable way to select the initial default.
			Config: config("dokploy_project.test.production_environment_id"),
			Check:  resource.TestCheckResourceAttrPair(addr, "environment_id", "dokploy_project.test", "production_environment_id"),
		},
		{
			Config: config("dokploy_environment.second.id"),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: resource.TestCheckResourceAttrPair(addr, "environment_id", "dokploy_environment.second", "id"),
		},
	}
}

// ServiceVersion returns the version index of the swarm service appName on
// the rig. Each deploy updates the service and raises the index.
func ServiceVersion(appName string) (string, error) {
	inRig := rigExists(rigContainer())
	out, err := rigDocker(rigContainer(), inRig, "service", "inspect", "--format", "{{.Version.Index}}", appName).Output()
	return strings.TrimSpace(string(out)), err
}

// ProviderOnlySteps prove that a change of provider-only attributes alone
// starts no deploy. config renders the configuration with extra attribute
// lines. marker reads a value from the server that changes on each deploy.
// The steps create the service, apply each change, and then go back to the
// first configuration. After each change the marker must be the same as
// after the create, and the next plan must be empty.
func ProviderOnlySteps(addr string, config func(extra string) string, marker func(s *terraform.State) (string, error), changes ...string) []resource.TestStep {
	var first string
	steps := []resource.TestStep{{
		Config: config(""),
		Check: func(s *terraform.State) (err error) {
			first, err = marker(s)
			return err
		},
	}}
	for _, extra := range append(changes, "") {
		steps = append(steps, resource.TestStep{
			Config: config(extra),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: func(s *terraform.State) error {
				got, err := marker(s)
				if err == nil && got != first {
					err = fmt.Errorf("a provider-only change deployed %s: marker %q, want %q", addr, got, first)
				}
				return err
			},
		})
	}
	return steps
}

// FailedMoveSteps prove that a failed update does not lose the move of a
// secret to its write-only companion. plain sets the secret in the plain
// attribute. failing moves it to the companion without a version, together
// with a setting that makes the update fail. moved is failing without that
// setting: its plan must still hold the update.
func FailedMoveSteps(addr, plain, failing, moved string, failure *regexp.Regexp, check resource.TestCheckFunc) []resource.TestStep {
	return []resource.TestStep{
		{Config: plain},
		{Config: failing, ExpectError: failure},
		{
			Config: moved,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: check,
		},
	}
}
