// Package database implements one generic Terraform resource engine shared
// by every Dokploy database engine (postgres, mysql, mariadb, mongo, redis).
// A Kind supplies the engine-specific data (name, credential attributes, and
// adapters over that engine's client methods); the generic CRUD in
// resource.go never branches on which engine it is running.
//
// This split exists because Task 2's introspection (internal/client/doc.go,
// "Database engines: postgres, mysql, mariadb, mongo, redis") proved the five
// engines are NOT one interchangeable shape: the credential field set at
// .create varies (mongo has no databaseName; redis has neither databaseName
// nor databaseUser), and mysql/mariadb's databaseRootPassword is
// server-generated with its own dialect-C exception on update. Kind is the
// seam that keeps all of that engine variation out of the CRUD engine.
package database

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
	"github.com/vanillauys/terraform-provider-dokploy/internal/swarm"
	"github.com/vanillauys/terraform-provider-dokploy/internal/tfutil"
)

// Kind describes one Dokploy database engine. All engine variation lives
// here; the generic CRUD never branches on engine identity.
type Kind struct {
	Name      string // resource suffix + error noun: "postgres"
	HumanName string // "PostgreSQL", for most descriptions
	// ShortName and ExampleDockerImage plug the two schema descriptions that
	// the shipped postgres docs do NOT phrase as "<HumanName> ...": "id" says
	// "Postgres service id." (not "PostgreSQL service id."), and
	// "docker_image" needs a concrete, pullable example tag. Both are byte-
	// identical-docs requirements, verified by diffing docs/resources/
	// postgres.md against a single-HumanName-template rendering.
	ShortName          string // "Postgres"
	ExampleDockerImage string // "postgres:16-alpine"
	// DockerImageCaveat is appended to the docker_image attribute's
	// description when non-empty. Only mariadb and mongo set it: doc.go
	// records that their server-side default images (mariadb:6, mongo:15)
	// do not exist on Docker Hub, and Create's Deploy call (resource.go,
	// gated on deploy_on_change, which defaults to true) means a first
	// apply with docker_image omitted creates the record and then fails
	// the deploy with a manifest-unknown error — a trap the registry
	// page's own description should name, not leave to the README/
	// CHANGELOG/examples alone. postgres/mysql/redis's real default images
	// pull fine, so they leave this empty.
	DockerImageCaveat string
	// CredentialAttrs are the engine-specific attributes between the
	// uniform set and database_password (postgres: database_name +
	// database_user, both Required + RequiresReplace). Task 2's doc.go
	// record decides each engine's list.
	CredentialAttrs []CredentialAttr
	// ReplicaSets adds the `replica_sets` attribute, a bool that mongo.create
	// and mongo.update accept as replicaSets (#51). Only MongoKind sets it:
	// it is a topology switch, not a string credential, so it cannot ride
	// on CredentialAttrs. The generic engine reads and writes it only when
	// this flag is set; every other Kind's schema has no such attribute.
	ReplicaSets bool
	Client      KindClient
}

// CredentialAttr describes one engine-specific credential attribute, layered
// on top of the uniform set (which always includes database_password).
type CredentialAttr struct {
	TFName          string // "database_name"
	Description     string
	Required        bool
	RequiresReplace bool
	// Sensitive also gives the attribute the two write-only companions
	// `<TFName>_wo` and `<TFName>_wo_version` (schemaAttributes, through
	// tfutil.WriteOnlyCompanions), and the generic engine then keeps the
	// server's value out of the state whenever the config uses the
	// companion (genericModel.writeOnly in model.go).
	Sensitive bool
	// Computed marks a server-generated credential attribute, modelled as
	// Optional+Computed+UseStateForUnknown rather than Required — this is
	// what mysql/mariadb's databaseRootPassword needs (doc.go: "server
	// generates a random value if omitted, never blank"). A Computed
	// credential attr is never RequiresReplace: it is meant to be
	// updatable, per doc.go's recorded dialect-C exception on
	// mysql.update/mariadb.update (absent key keeps the old value like the
	// rest of dialect B, but an explicit null 400s — only "" clears it).
	// That wire-level nuance is the concrete KindClient.Update adapter's
	// job (Tasks 5-7); the generic engine only needs to know this
	// attribute is settable and refreshable, which Computed expresses.
	Computed bool
	// DeployTrigger marks a credential attribute whose value the running
	// container does not pick up from a plain Update call alone — only a
	// subsequent Deploy actually applies it. Added for wave-2 task 5 after
	// live evidence (v0.29.13, 2026-07-27) that this is a real, not
	// hypothetical, split for mysql's databaseRootPassword: calling
	// mysql.update with a new value changes the STORED record
	// (mysql.one reports the new password immediately) but leaves the
	// live docker service's MYSQL_ROOT_PASSWORD environment variable
	// completely unchanged (verified with `docker service inspect` against
	// the acceptance rig, before and after the update, with no deploy
	// call in between) — only a following mysql.deploy rewrites the
	// service spec's env and the value takes effect. This mirrors exactly
	// why database_password (in the uniform set) is already a deploy
	// trigger: a credential the server stores separately from the
	// container's actual runtime configuration needs an explicit deploy
	// to converge, or Terraform would report success while the real
	// database keeps its old credential indefinitely - a silent
	// desired-vs-actual drift, not merely a cosmetic diff. RequiresReplace
	// attributes never reach Update at all, so this only has an effect on
	// Computed attributes in practice, but it is declared independently of
	// Computed (rather than implied by it) since deploy-propagation is a
	// distinct, separately-verifiable property of one specific field, not
	// every Computed credential automatically shares it. See
	// deployNeeded's doc comment in model.go for how this is consumed.
	DeployTrigger bool
}

// schemaAttribute builds this credential attribute's Terraform schema
// representation. Every CredentialAttr is a string: the fixed interface
// deliberately has no Type field, matching Task 2's evidence that all
// per-engine credential fields (databaseName, databaseUser,
// databaseRootPassword) are strings.
func (ca CredentialAttr) schemaAttribute() schema.Attribute {
	// The struct comment on Computed above says "a Computed credential attr
	// is never RequiresReplace", but nothing enforced that until now — a
	// future Kind could set both, and this function would silently apply
	// RequiresReplace() and UseStateForUnknown() together without warning
	// (that combination is legal in general - app_name in schemaAttributes
	// below does exactly that - it just was never meant to be for a
	// CredentialAttr). Panicking here makes the doc comment's claim true by
	// construction: any Kind that violates it fails immediately at schema
	// build (every acceptance and unit test run), never silently
	// (wave-2 task 9 carry item C10).
	if ca.Computed && ca.RequiresReplace {
		panic(fmt.Sprintf("database.CredentialAttr %q: Computed and RequiresReplace are both set; "+
			"a Computed credential attribute is meant to be updatable in place (see the Computed field's doc comment), never replaced", ca.TFName))
	}
	var mods []planmodifier.String
	if ca.RequiresReplace {
		mods = append(mods, stringplanmodifier.RequiresReplace())
	}
	if ca.Computed && ca.Sensitive {
		// A Computed secret has write-only companions, and its prior state
		// is null while the companion is in use. UseStateForUnknown would
		// copy that null forward as a known value, which breaks the switch
		// back to the server-generated value; see tfutil.ComputedSecretPlan.
		mods = append(mods, tfutil.ComputedSecretPlan(ca.TFName))
	} else if ca.Computed {
		// Mirrors docker_image/app_name below: a server-computed value that
		// only ever changes through Terraform's own Update call, so
		// carrying the prior state forward on an unrelated plan is safe
		// (unlike `status`, which the server mutates out of Terraform's
		// control — see the comment on that attribute in resource.go/
		// kind.go's schemaAttributes).
		mods = append(mods, stringplanmodifier.UseStateForUnknown())
		// NOT a stringvalidator.LengthAtLeast(1) here, deliberately: "" is
		// only a problem at CREATE (see checkCredentialsCreatable in
		// resource.go for that guard) — on UPDATE it is the server's own
		// documented, live-verified way to clear this field back to empty
		// (UpdateMysqlRequest's doc comment in internal/client/mysql.go). A
		// schema-level Validator runs on every plan regardless of create vs.
		// update (ValidateResourceConfig has no state to distinguish them),
		// so it would have silently taken away that real, working clear-to-
		// empty capability along with fixing the create-time footgun
		// (wave-2 task 9 carry item C3 — caught before shipping, not by a
		// test: nothing exercises the update-to-empty path today either).
	}
	return schema.StringAttribute{
		Required:      ca.Required,
		Optional:      !ca.Required,
		Computed:      ca.Computed,
		Sensitive:     ca.Sensitive,
		Description:   ca.Description,
		PlanModifiers: mods,
	}
}

// Object is the engine-neutral read shape adapters map client structs into.
type Object struct {
	ID, Name, AppName, EnvironmentID, DockerImage, ApplicationStatus, CreatedAt string
	Description, Env, ServerID                                                  *string
	ExternalPort                                                                *int64
	// DatabasePassword is not part of the fixed CreateSpec/UpdateSpec-only
	// wording of the brief's sketch, but Read/flatten needs it: postgres's
	// shipped flatten() re-syncs database_password from the server on every
	// Read for drift detection (a config-supplied value going stale
	// server-side, e.g. changed out-of-band, must show up as a diff on the
	// next plan). Object had no field for it in the brief's literal sketch;
	// omitting it here would silently drop that drift-detection behavior
	// for every engine, which is exactly the kind of gap the brief's
	// standing warning asks to be designed around rather than shipped
	// silently. See kind.go's package doc and the task-3 report.
	DatabasePassword string
	Credentials      map[string]string // keyed by CredentialAttr.TFName
	// NetworkIDs and DetachDokployNetwork are the v0.30.0 network attachment
	// fields, uniform across every engine and every Dokploy service type
	// (see internal/resources/application/model.go for the same pair on
	// application). NetworkIDs is nil when the service has no extra
	// networks attached.
	NetworkIDs           []string
	DetachDokployNetwork bool
	// AssignedTo is the assignee of the service (v0.31.9), nil when the
	// service has none.
	AssignedTo *string
	// The operational settings of the .update endpoints (#51), the same
	// embedded block every engine's read struct carries. ReplicaSets is
	// meaningful only for a Kind with ReplicaSets set.
	client.ServiceResources
	// The Swarm service specification (v1.8.0, #69), the same embedded
	// block every engine's read struct carries.
	client.Swarm
	ReplicaSets bool
}

// CreateSpec is the engine-neutral input to KindClient.Create.
type CreateSpec struct {
	Name, AppName, DockerImage, EnvironmentID string
	Description, ServerID                     *string
	DatabasePassword                          string
	Credentials                               map[string]string
	// ReplicaSets is the one operational setting a create endpoint accepts
	// (mongo.create). Every other one goes through the follow-up Update.
	ReplicaSets bool
}

// UpdateSpec is the engine-neutral input to KindClient.Update.
type UpdateSpec struct {
	ID, Name, DockerImage, DatabasePassword string
	Description                             *string
	// Credentials carries the CURRENT (planned) value of every Computed
	// CredentialAttr, keyed by TFName, on every Update call — mirroring how
	// Name/DockerImage/DatabasePassword are always resent regardless of
	// whether they individually changed. This is the extension the brief
	// pre-blessed ("If UpdateSpec needs engine-varying fields ... extend it
	// with a Credentials map[string]string") for mysql/mariadb's
	// databaseRootPassword: the generic engine populates it uniformly for
	// every Kind; a Kind with no Computed CredentialAttrs (postgres today)
	// simply never has anything to put in it. Values are plain strings
	// (never pointers), matching dialect C's established convention
	// (internal/client/doc.go): the caller maps a null config value to ""
	// and the adapter decides how its engine's wire dialect treats that.
	Credentials map[string]string
	// NetworkIDs and DetachDokployNetwork are the v0.30.0 network attachment
	// fields. NetworkIDs is a pointer so a null plan value (attribute
	// omitted or explicitly cleared) can be told apart from an empty list -
	// see tfutil.StringSetRequest, which produces this shape.
	NetworkIDs           *[]string
	DetachDokployNetwork bool
	// The operational settings (#51), the same embedded block every
	// engine's update request carries: a nil pointer reaches the wire as an
	// explicit null and clears the stored value; Replicas always carries a
	// concrete value; a nil Args clears.
	client.ServiceResourcesUpdate
	// The Swarm service specification (v1.8.0, #69): a nil column reaches
	// the wire as an explicit null and clears the stored value.
	client.Swarm
	ReplicaSets bool
}

// KindClient adapts one engine's client methods to the CreateSpec/Object/
// UpdateSpec shapes above. Every function is already bound to a concrete
// *client.Client; see postgres.go's PostgresKind for how that binding
// survives the framework's factory-caching (documented there).
type KindClient struct {
	Create           func(ctx context.Context, s CreateSpec) (*Object, error)
	Get              func(ctx context.Context, id string) (*Object, error)
	Update           func(ctx context.Context, s UpdateSpec) error
	SaveEnvironment  func(ctx context.Context, id string, env *string) error
	SaveExternalPort func(ctx context.Context, id string, port *int64) error
	Deploy           func(ctx context.Context, id string) error
	Delete           func(ctx context.Context, id string) error
	// ChangePassword sets the password attribute named by attr inside the
	// running database. It is nil for redis, which reads its password at
	// each start, so a deploy applies it.
	ChangePassword func(ctx context.Context, id, attr, password string) error
	// Move sets the environment of the service through <engine>.move.
	Move func(ctx context.Context, id, targetEnvironmentID string) error
	// Reassigner sets assigned_to through project.reassign (v0.31.9).
	Reassigner tfutil.Reassigner
	// ListByEnvironment lists this engine's services in one environment, for
	// the data source's by-name lookup (Task 4). It is added to KindClient
	// rather than left as a bespoke per-package call because the generic
	// data-source engine (internal/datasources/database) is Kind-agnostic
	// the same way the generic resource engine above it is: it cannot call
	// client.EnvironmentServices + client.FindServiceByName directly (those
	// operate on client.ServiceRef, a client-package type the data-source
	// engine has no business knowing about), so each Kind adapts its own
	// engine's slice of client.EnvironmentServices into the engine-neutral
	// Object shape here. Only Object.ID and Object.Name are populated by
	// this call — it exists solely to resolve a name to an id; the
	// subsequent Get(ctx, id) is what fills in the rest, exactly like the
	// postgres data source did before this task (see doc comment on
	// PostgresKind's ListByEnvironment below).
	ListByEnvironment func(ctx context.Context, environmentID string) ([]Object, error)
}

// passwordChanger returns the ChangePassword of an engine whose image reads
// the password only on an empty data directory.
func passwordChanger(c *client.Client, router string) func(ctx context.Context, id, attr, password string) error {
	return func(ctx context.Context, id, attr, password string) error {
		return c.ChangeDatabasePassword(ctx, router, id, password, attr == "database_root_password")
	}
}

// passwordChangeNote says what a password change does, for the schema.
func (k Kind) passwordChangeNote() string {
	if k.Client.ChangePassword == nil {
		return "A change starts a redeploy, which applies the new password."
	}
	return "A change sets the new password in the running database, and then starts a redeploy. " +
		"If the database does not run, the provider only stores the password in Dokploy and shows a warning."
}

// limitUnitNote is the shared tail of the four resource limit descriptions.
const limitUnitNote = "Dokploy reads the value with `parseInt`, so a Docker-style suffix such as `512m` or a fraction such as `0.5` " +
	"is not valid: the provider rejects it at plan time, because Dokploy would read `512m` as `512` and `0.5` as no limit. " +
	"A change starts a redeploy."

// wholeNumber rejects every limit value Dokploy's parseInt would silently
// misread (see the comment on the limit attributes in schemaAttributes).
var wholeNumber = stringvalidator.RegexMatches(regexp.MustCompile(`^[1-9][0-9]*$`), "must be a whole number of bytes or nano-CPUs, with no unit suffix or fraction")

// schemaAttributes builds the full attribute map for one Kind: the uniform
// set every engine shares, that Kind's CredentialAttrs, and the shared
// deploy-engine attributes (tfutil.DeployAttributes).
func schemaAttributes(k Kind) map[string]schema.Attribute {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:      true,
			Description:   k.ShortName + " service id.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"name": schema.StringAttribute{Required: true, Description: "Display name of the database service."},
		"environment_id": schema.StringAttribute{
			Required: true,
			Description: "Id of the environment that holds this service. Use `dokploy_project.production_environment_id` for the default environment. " +
				tfutil.EnvironmentMoveNote,
		},
		// database_password is Optional, not Required, only because its
		// write-only companion can replace it: the ExactlyOneOf validator on
		// database_password_wo (tfutil.WriteOnlyCompanions) still demands one
		// of the two. A config from before the companions is unchanged.
		"database_password": schema.StringAttribute{
			Optional:    true,
			Sensitive:   true,
			Description: k.HumanName + " password. Set this attribute or `database_password_wo`. " + k.passwordChangeNote(),
		},
		"docker_image": schema.StringAttribute{
			Optional:      true,
			Computed:      true,
			Description:   k.ShortName + " Docker image, for example `" + k.ExampleDockerImage + "`. If you omit it, the server default applies." + k.DockerImageCaveat,
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"description": schema.StringAttribute{Optional: true, Description: "Free-form description."},
		"env": schema.StringAttribute{
			Optional:    true,
			Description: "Extra environment variables in the native Dokploy multiline `KEY=value` format. Use Terraform sensitive variables for secret values. An omitted value and `\"\"` both read back as null. Omit the attribute to clear it.",
		},
		"external_port": schema.Int64Attribute{
			Optional:    true,
			Description: "Host port for " + k.HumanName + ". If unset, the database stays internal. A change starts a redeploy, also when `deploy_on_change` is `false`.",
		},
		"app_name":        tfutil.AppNameAttribute(),
		"app_name_prefix": tfutil.AppNamePrefixAttribute(),
		"server_id": schema.StringAttribute{
			Optional:      true,
			Description:   "Id of the remote server that runs the service. Defaults to the Dokploy host. A change replaces the service.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"network_ids": schema.SetAttribute{
			Optional:    true,
			ElementType: types.StringType,
			Description: "Ids of the Dokploy network records to attach this service to. " +
				"Each network must use the `overlay` driver: Dokploy ignores a `bridge` network without an error. " +
				"The attachment applies on the next deploy. Omit it to keep only the default `dokploy-network`. " +
				"An empty set is not valid. Omit the attribute instead.",
			Validators: []validator.Set{setvalidator.SizeAtLeast(1)},
		},
		"detach_dokploy_network": schema.BoolAttribute{
			Optional: true, Computed: true, Default: booldefault.StaticBool(false),
			Description: "Detach the shared `dokploy-network` from this service. Defaults to `false`. " +
				"Without `network_ids`, the service then has no shared network, so other services cannot reach it. A change applies on the next deploy.",
		},
		// The operational settings (#51). Every one applies on the next
		// deploy, so each is a deploy trigger (deployNeeded in model.go).
		// The command is a plain Optional string: a "" cannot round-trip
		// (flatten collapses it to null through tfutil.StringOrNull), so
		// LengthAtLeast(1) rejects it at plan time. The four limits are
		// strings on the wire, but Dokploy reads each with
		// Number.parseInt and hands the result to swarm as raw bytes or
		// nano-CPUs (calculateResources, probed 2026-09-16: "512m" deploys
		// as 512 bytes and fails the 4 MiB minimum; "0.5" parses as 0 and
		// sets no limit at all), so wholeNumber rejects every other shape
		// at plan time. replicas mirrors dokploy_libsql: the wire field is
		// a plain int64, never null, so it carries a Default.
		"command": schema.StringAttribute{
			Optional: true,
			Description: "Override the container command. A change starts a redeploy. " +
				"For Redis, `command` or `args` replaces the generated command that sets the password, so add `--requirepass` to your own command.",
			Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"args": schema.ListAttribute{
			Optional:    true,
			ElementType: types.StringType,
			Description: "Arguments for the container command, in order. A change starts a redeploy. An empty list is not valid. Omit the attribute instead.",
			Validators:  []validator.List{listvalidator.SizeAtLeast(1)},
		},
		"cpu_limit": schema.StringAttribute{
			Optional:    true,
			Description: "Hard CPU limit in nano-CPUs, as a whole number in a string: `\"1000000000\"` is one CPU, `\"500000000\"` half a CPU. " + limitUnitNote,
			Validators:  []validator.String{wholeNumber},
		},
		"cpu_reservation": schema.StringAttribute{
			Optional:    true,
			Description: "Reserved CPU in nano-CPUs, as a whole number in a string: `\"250000000\"` is a quarter CPU. " + limitUnitNote,
			Validators:  []validator.String{wholeNumber},
		},
		"memory_limit": schema.StringAttribute{
			Optional:    true,
			Description: "Hard memory limit in bytes, as a whole number in a string: `\"536870912\"` is 512 MiB. " + limitUnitNote,
			Validators:  []validator.String{wholeNumber},
		},
		"memory_reservation": schema.StringAttribute{
			Optional:    true,
			Description: "Reserved memory in bytes, as a whole number in a string: `\"268435456\"` is 256 MiB. " + limitUnitNote,
			Validators:  []validator.String{wholeNumber},
		},
		"replicas": schema.Int64Attribute{
			Optional: true,
			Computed: true,
			Default:  int64default.StaticInt64(1),
			Description: "Number of container replicas. Defaults to `1`. A change starts a redeploy. " +
				"If `swarm.mode` is set, Dokploy uses the mode and ignores this attribute. Set `replicas` or `swarm.mode`, not both: the provider rejects the pair at plan time.",
		},
		"swarm": swarm.Attribute(),
		// status deliberately has NO UseStateForUnknown: it is genuinely
		// server-mutable (a deploy moves it idle -> running -> done), so
		// pinning the prior value as a *known* plan value makes Terraform core
		// reject the apply with "Provider produced inconsistent result after
		// apply". See the long note on the same attribute in
		// internal/resources/application/resource.go.
		"status": schema.StringAttribute{Computed: true, Description: "Service status from Dokploy."},
		// created_at is immutable server-side, so pinning it is always safe.
		"created_at": schema.StringAttribute{
			Computed:      true,
			Description:   "Creation timestamp from the server.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"assigned_to": tfutil.AssignedToAttribute(),
	}
	if k.ReplicaSets {
		attrs["replica_sets"] = schema.BoolAttribute{
			Optional: true, Computed: true, Default: booldefault.StaticBool(false),
			Description: "Run " + k.HumanName + " as a replica set instead of a standalone instance. Defaults to `false`. " +
				"With `true`, Dokploy starts the replica set `rs0` with one member and ignores `args`. A change starts a redeploy.",
		}
	}
	for _, ca := range k.CredentialAttrs {
		attrs[ca.TFName] = ca.schemaAttribute()
		if !ca.Sensitive {
			continue
		}
		// Every Sensitive credential attribute gets the write-only pair
		// (see the Sensitive field's doc comment). A Computed one keeps its
		// "omit both and the server generates" shape, so the pair only
		// conflicts with the plain attribute; it does not demand one.
		note := ""
		if ca.DeployTrigger {
			note = "A version change starts a redeploy."
		}
		for name, attr := range tfutil.WriteOnlyCompanions(ca.TFName, tfutil.WriteOnlyOptions{Effect: note}) {
			attrs[name] = attr
		}
	}
	for name, attr := range tfutil.WriteOnlyCompanions("database_password", tfutil.WriteOnlyOptions{ExactlyOne: true, Effect: "A version change starts a redeploy."}) {
		attrs[name] = attr
	}
	for name, attr := range tfutil.DeployAttributes() {
		attrs[name] = attr
	}
	return attrs
}
