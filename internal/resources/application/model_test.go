package application

import (
	"context"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
)

func strPtr(s string) *string { return &s }

func TestFlattenSourceDockerOnly(t *testing.T) {
	app := &client.Application{
		ApplicationID:     "app1",
		Name:              "web",
		AppName:           "web-a1b2",
		EnvironmentID:     "e1",
		ApplicationStatus: "done",
		SourceType:        "docker",
		DockerImage:       strPtr("traefik/whoami:v1.10"),
		BuildType:         "nixpacks",
		CreatedAt:         "2026-07-23T10:00:00.000Z",
	}
	var m resourceModel
	diags := flatten(context.Background(), app, &m)
	if diags.HasError() {
		t.Fatalf("diags: %v", diags)
	}
	if m.Docker.IsNull() {
		t.Error("docker source must be populated")
	}
	if !m.Github.IsNull() || !m.Git.IsNull() {
		t.Error("inactive source blocks must be null")
	}
	var d dockerModel
	m.Docker.As(context.Background(), &d, objectAsOptions)
	if d.Image.ValueString() != "traefik/whoami:v1.10" {
		t.Errorf("docker = %+v", d)
	}
	var b buildModel
	m.Build.As(context.Background(), &b, objectAsOptions)
	if b.Type.ValueString() != "nixpacks" {
		t.Errorf("build = %+v", b)
	}
}

func TestFlattenSourceGithubOnly(t *testing.T) {
	app := &client.Application{
		ApplicationID:     "app1",
		Name:              "web",
		AppName:           "web-a1b2",
		EnvironmentID:     "e1",
		ApplicationStatus: "done",
		SourceType:        "github",
		Owner:             strPtr("vanillauys"),
		Repository:        strPtr("vanillauys-app"),
		Branch:            strPtr("master"),
		BuildPath:         strPtr("/"),
		GithubID:          strPtr("gh-1"),
		BuildType:         "nixpacks",
		CreatedAt:         "2026-07-23T10:00:00.000Z",
	}
	var m resourceModel
	if diags := flatten(context.Background(), app, &m); diags.HasError() {
		t.Fatalf("diags: %v", diags)
	}
	if m.Github.IsNull() {
		t.Fatal("github source must be populated")
	}
	if !m.Git.IsNull() || !m.Docker.IsNull() {
		t.Error("inactive source blocks must be null")
	}
	var gh githubModel
	m.Github.As(context.Background(), &gh, objectAsOptions)
	if gh.Owner.ValueString() != "vanillauys" || gh.Repository.ValueString() != "vanillauys-app" ||
		gh.Branch.ValueString() != "master" || gh.BuildPath.ValueString() != "/" || gh.GithubID.ValueString() != "gh-1" {
		t.Errorf("github = %+v", gh)
	}
}

// A github application whose optional fields the server reports as null must
// flatten to null attributes, not to "" — otherwise every plan would show a
// `"" -> null` diff for them.
func TestFlattenSourceGithubNilFields(t *testing.T) {
	app := &client.Application{
		ApplicationID: "app1",
		SourceType:    "github",
		Owner:         strPtr("vanillauys"),
		Repository:    strPtr("vanillauys-app"),
		Branch:        strPtr("master"),
		BuildType:     "nixpacks",
	}
	var m resourceModel
	if diags := flatten(context.Background(), app, &m); diags.HasError() {
		t.Fatalf("diags: %v", diags)
	}
	var gh githubModel
	m.Github.As(context.Background(), &gh, objectAsOptions)
	if !gh.BuildPath.IsNull() || !gh.GithubID.IsNull() {
		t.Errorf("nil server fields must map to null, got build_path=%v github_id=%v", gh.BuildPath, gh.GithubID)
	}
}

func TestDeployNeededApplication(t *testing.T) {
	ctx := context.Background()
	docker := func(image string) types.Object {
		obj, _ := types.ObjectValueFrom(ctx, dockerAttrTypes, dockerModel{
			Image:       types.StringValue(image),
			Username:    types.StringNull(),
			Password:    types.StringNull(),
			RegistryURL: types.StringNull(),
		})
		return obj
	}
	base := func() resourceModel {
		return resourceModel{
			Name:   types.StringValue("web"),
			Docker: docker("nginx:1"),
			Github: types.ObjectNull(githubAttrTypes),
			Git:    types.ObjectNull(gitAttrTypes),
			Build:  types.ObjectNull(buildAttrTypes),
			Env:    types.StringValue("A=1"),
			// A zero-value types.List is NOT equal to itself: ListValue.Equal
			// compares element types, and the zero value's is nil. The
			// framework always hands us a typed null in real use, but a
			// hand-built fixture has to say so explicitly or every comparison
			// against it reports a spurious change. types.Set has the same
			// trap.
			WatchPaths: types.ListNull(types.StringType),
			NetworkIDs: types.SetNull(types.StringType),
			Args:       types.ListNull(types.StringType),
		}
	}
	state, plan := base(), base()
	if deployNeeded(plan, state) {
		t.Error("identical models must not trigger a deploy")
	}
	for name, change := range map[string]func(*resourceModel){
		"replicas":           func(m *resourceModel) { m.Replicas = types.Int64Value(2) },
		"cpu_limit":          func(m *resourceModel) { m.CPULimit = types.StringValue("1") },
		"memory_limit":       func(m *resourceModel) { m.MemoryLimit = types.StringValue("1") },
		"cpu_reservation":    func(m *resourceModel) { m.CPUReservation = types.StringValue("1") },
		"memory_reservation": func(m *resourceModel) { m.MemoryReservation = types.StringValue("1") },
		"command":            func(m *resourceModel) { m.Command = types.StringValue("sh") },
		"args":               func(m *resourceModel) { m.Args = types.ListValueMust(types.StringType, nil) },
		"registry_id":        func(m *resourceModel) { m.RegistryID = types.StringValue("r1") },
		"build_server_id":    func(m *resourceModel) { m.BuildServerID = types.StringValue("s1") },
		"build_registry_id":  func(m *resourceModel) { m.BuildRegistryID = types.StringValue("r1") },
	} {
		plan = base()
		change(&plan)
		if !deployNeeded(plan, state) {
			t.Errorf("a change of %s must trigger a deploy", name)
		}
	}
	plan = base()
	plan.Name = types.StringValue("renamed")
	if deployNeeded(plan, state) {
		t.Error("name is not a deploy trigger")
	}
	plan = base()
	plan.Docker = docker("nginx:2")
	if !deployNeeded(plan, state) {
		t.Error("docker source change must trigger a deploy")
	}
	plan = base()
	plan.Env = types.StringValue("A=2")
	if !deployNeeded(plan, state) {
		t.Error("env change must trigger a deploy")
	}
}

// unchangedExceptStatus gates ModifyPlan's decision to carry the prior
// `status` forward. If it ever returns true while some other attribute
// really did change, ModifyPlan would pin a known status into a plan that
// does get applied — exactly the "Provider produced inconsistent result
// after apply" failure the plan modifier was removed to avoid. This test
// walks resourceModel by reflection so a newly added field that
// unchangedExceptStatus forgets to compare fails the build's tests rather
// than silently widening that hole.
func TestUnchangedExceptStatusCoversEveryField(t *testing.T) {
	ctx := context.Background()
	dockerImage := func(image string) types.Object {
		obj, d := types.ObjectValueFrom(ctx, dockerAttrTypes, dockerModel{
			Image:       types.StringValue(image),
			Username:    types.StringNull(),
			Password:    types.StringNull(),
			RegistryURL: types.StringNull(),
		})
		if d.HasError() {
			t.Fatalf("building docker object: %v", d)
		}
		return obj
	}
	docker, otherDocker := dockerImage("nginx:1"), dockerImage("nginx:2")
	base := resourceModel{
		ID:            types.StringValue("app1"),
		Name:          types.StringValue("web"),
		Description:   types.StringValue("desc"),
		EnvironmentID: types.StringValue("e1"),
		AppName:       types.StringValue("web-a1b2"),
		ServerID:      types.StringValue("s1"),
		Github:        types.ObjectNull(githubAttrTypes),
		Git:           types.ObjectNull(gitAttrTypes),
		Docker:        docker,
		Build:         types.ObjectNull(buildAttrTypes),
		Env:           types.StringValue("A=1"),
		BuildArgs:     types.StringValue("B=2"),
		BuildSecrets:  types.StringValue("S=3"),
		// Both bools are true so the reflection sweep below, which mutates
		// every types.Bool to false, produces a real change for them.
		CreateEnvFile:     types.BoolValue(true),
		EnableSubmodules:  types.BoolValue(true),
		WatchPaths:        types.ListNull(types.StringType),
		AutoDeploy:        types.BoolValue(true),
		Replicas:          types.Int64Value(2),
		CPULimit:          types.StringValue("0.5"),
		MemoryLimit:       types.StringValue("512m"),
		CPUReservation:    types.StringValue("0.25"),
		MemoryReservation: types.StringValue("256m"),
		Command:           types.StringValue("/bin/run"),
		// Same zero-value trap as WatchPaths: a bare types.List is not equal
		// to itself, so a hand-built fixture must state the element type.
		Args:              types.ListNull(types.StringType),
		RegistryID:        types.StringValue("reg1"),
		Status:            types.StringValue("done"),
		CreatedAt:         types.StringValue("2026-07-23T10:00:00.000Z"),
		DeployOnChange:    types.BoolValue(true),
		DeploymentTimeout: types.StringValue("10m"),
		// A zero-value types.Set has the same self-inequality trap as
		// WatchPaths/Args above, so it must be a typed null here too.
		NetworkIDs: types.SetNull(types.StringType),
		// True, like the other bools in this fixture, so the mutation sweep
		// below (which sets every types.Bool to false) produces a real change.
		DetachDokployNetwork: types.BoolValue(true),
		Title:                types.StringValue("Web"),
		Subtitle:             types.StringValue("Site"),
		Icon:                 types.StringValue("lucide:globe"),
		PreviewDeployments:   types.ObjectNull(previewAttrTypes),
		Rollback:             types.ObjectNull(rollbackAttrTypes),
		BuildServerID:        types.StringValue("srv"),
		BuildRegistryID:      types.StringValue("reg"),
		CleanCache:           types.BoolValue(true),
		DropBuildPath:        types.StringValue("/drop"),
	}
	if !unchangedExceptStatus(base, base) {
		t.Fatal("identical models must compare equal")
	}

	rv := reflect.ValueOf(base)
	for i := range rv.NumField() {
		field := rv.Type().Field(i)
		mutated := base
		target := reflect.ValueOf(&mutated).Elem().Field(i)
		switch target.Interface().(type) {
		case types.String:
			target.Set(reflect.ValueOf(types.StringValue("mutated")))
		case types.Bool:
			target.Set(reflect.ValueOf(types.BoolValue(false)))
		case types.Int64:
			target.Set(reflect.ValueOf(types.Int64Value(99)))
		case types.Object:
			target.Set(reflect.ValueOf(otherDocker))
		case types.List:
			target.Set(reflect.ValueOf(types.ListValueMust(types.StringType,
				[]attr.Value{types.StringValue("mutated")})))
		case types.Set:
			target.Set(reflect.ValueOf(types.SetValueMust(types.StringType,
				[]attr.Value{types.StringValue("mutated")})))
		default:
			t.Fatalf("field %s has unhandled type %T: extend this test AND unchangedExceptStatus",
				field.Name, target.Interface())
		}
		// Every field except Status must be detected as a change.
		want := field.Name == "Status"
		if got := unchangedExceptStatus(mutated, base); got != want {
			t.Errorf("unchangedExceptStatus with %s mutated = %v, want %v (unchangedExceptStatus is missing this field)",
				field.Name, got, want)
		}
	}
}
