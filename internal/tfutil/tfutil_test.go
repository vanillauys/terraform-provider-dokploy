package tfutil

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
)

func TestParseTimeout(t *testing.T) {
	d, err := ParseTimeout(types.StringValue("10m"))
	if err != nil || d != 10*time.Minute {
		t.Errorf("d=%v err=%v", d, err)
	}
	// Null falls back to the spec default of 15m.
	d, err = ParseTimeout(types.StringNull())
	if err != nil || d != 15*time.Minute {
		t.Errorf("null: d=%v err=%v", d, err)
	}
	if _, err = ParseTimeout(types.StringValue("banana")); err == nil {
		t.Error("invalid duration accepted")
	}
}

func TestDeployAttributes(t *testing.T) {
	attrs := DeployAttributes()
	for _, name := range []string{"deploy_on_change", "deployment_timeout"} {
		if _, ok := attrs[name]; !ok {
			t.Errorf("missing %s", name)
		}
	}
}

// ImportDeployDefaults writes DefaultDeployOnChange / DefaultDeploymentTimeout
// into imported state, and the framework re-applies the *schema* defaults on
// every plan. If the two ever disagree, `terraform import` silently goes back
// to producing a non-empty plan — the exact defect the constants were
// introduced to close. This asserts the schema really does default to the
// constants, rather than trusting that both call sites were updated together.
func TestDeployAttributeDefaultsMatchConstants(t *testing.T) {
	ctx := context.Background()
	attrs := DeployAttributes()

	boolAttr, ok := attrs["deploy_on_change"].(schema.BoolAttribute)
	if !ok {
		t.Fatalf("deploy_on_change is %T, want schema.BoolAttribute", attrs["deploy_on_change"])
	}
	boolResp := defaults.BoolResponse{}
	boolAttr.Default.DefaultBool(ctx, defaults.BoolRequest{}, &boolResp)
	if boolResp.PlanValue.ValueBool() != DefaultDeployOnChange {
		t.Errorf("deploy_on_change schema default = %v, but DefaultDeployOnChange = %v",
			boolResp.PlanValue, DefaultDeployOnChange)
	}

	strAttr, ok := attrs["deployment_timeout"].(schema.StringAttribute)
	if !ok {
		t.Fatalf("deployment_timeout is %T, want schema.StringAttribute", attrs["deployment_timeout"])
	}
	strResp := defaults.StringResponse{}
	strAttr.Default.DefaultString(ctx, defaults.StringRequest{}, &strResp)
	if strResp.PlanValue.ValueString() != DefaultDeploymentTimeout {
		t.Errorf("deployment_timeout schema default = %v, but DefaultDeploymentTimeout = %q",
			strResp.PlanValue, DefaultDeploymentTimeout)
	}

	// ParseTimeout's null fallback must agree too.
	d, err := ParseTimeout(types.StringNull())
	if err != nil {
		t.Fatalf("ParseTimeout(null): %v", err)
	}
	want, err := time.ParseDuration(DefaultDeploymentTimeout)
	if err != nil {
		t.Fatalf("DefaultDeploymentTimeout %q is not a valid duration: %v", DefaultDeploymentTimeout, err)
	}
	if d != want {
		t.Errorf("ParseTimeout(null) = %v, want %v", d, want)
	}
}

func TestClientFromProviderData(t *testing.T) {
	// The framework calls Configure once with a nil ProviderData, before the
	// provider itself is configured. That must be a silent no-op, not an
	// error: erroring there breaks every resource in the provider.
	c, diags := ClientFromProviderData(nil)
	if c != nil || diags.HasError() {
		t.Errorf("nil provider data: client = %v, diags = %v; want (nil, no error)", c, diags)
	}

	want, err := client.New("https://example.com", "k", false, "test")
	if err != nil {
		t.Fatal(err)
	}
	got, diags := ClientFromProviderData(want)
	if diags.HasError() {
		t.Errorf("diags = %v", diags)
	}
	if got != want {
		t.Errorf("client = %v, want %v", got, want)
	}

	got, diags = ClientFromProviderData("not a client")
	if got != nil {
		t.Errorf("client = %v, want nil", got)
	}
	if !diags.HasError() {
		t.Error("a wrongly-typed ProviderData must produce an error diagnostic")
	}
}

// TestStringSetOrNullCollapsesEmpty pins the v0.30.0 networkIds rule (see
// internal/client/doc.go, v0.30.0 section): a fresh record reads networkIds
// back as `[]`, and an explicit clear reads it back as a literal `null`. Both
// must collapse to a null set, or Read disagrees with config's null forever.
func TestStringSetOrNullCollapsesEmpty(t *testing.T) {
	ctx := context.Background()
	var diags diag.Diagnostics
	if got := StringSetOrNull(ctx, nil, &diags); !got.IsNull() {
		t.Errorf("nil -> %v, want null set", got)
	}
	if got := StringSetOrNull(ctx, []string{}, &diags); !got.IsNull() {
		t.Errorf("[] -> %v, want null set", got)
	}
	got := StringSetOrNull(ctx, []string{"a"}, &diags)
	if got.IsNull() || len(got.Elements()) != 1 {
		t.Errorf(`["a"] -> %v, want one-element set`, got)
	}
	if diags.HasError() {
		t.Fatal(diags)
	}
}

// TestStringSetRequestNullMeansNil pins the inverse: a null or unknown set
// must marshal as an explicit JSON null, which the v0.30.0 update endpoints
// read as "clear the field" (see internal/client/doc.go).
func TestStringSetRequestNullMeansNil(t *testing.T) {
	ctx := context.Background()
	var diags diag.Diagnostics
	if got := StringSetRequest(ctx, types.SetNull(types.StringType), &diags); got != nil {
		t.Errorf("null set -> %v, want nil", got)
	}
	set, _ := types.SetValueFrom(ctx, types.StringType, []string{"a"})
	got := StringSetRequest(ctx, set, &diags)
	if got == nil || len(*got) != 1 || (*got)[0] != "a" {
		t.Errorf("set -> %v, want &[a]", got)
	}
}

func TestSetStrings(t *testing.T) {
	if got := SetStrings(types.SetNull(types.StringType)); got != nil {
		t.Errorf("null = %v, want nil", got)
	}
	if got := SetStrings(types.SetUnknown(types.StringType)); got != nil {
		t.Errorf("unknown = %v, want nil", got)
	}
	if got := SetStrings(types.SetValueMust(types.StringType, nil)); got == nil || len(got) != 0 {
		t.Errorf("empty = %#v, want an empty non-nil slice, which marshals to []", got)
	}
	set := types.SetValueMust(types.StringType, []attr.Value{types.StringValue("b"), types.StringValue("a")})
	if got := SetStrings(set); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("set = %v, want [a b]", got)
	}
}

// TestStringListOrNullCollapsesEmpty and TestStringListRequestNullMeansNil
// pin the list twins of the set helpers, used by the `args` attribute of
// the database engines (#51): null and [] both read as a null list, and a
// null list is sent as an explicit JSON null.
func TestStringListOrNullCollapsesEmpty(t *testing.T) {
	ctx := context.Background()
	var diags diag.Diagnostics
	if got := StringListOrNull(ctx, nil, &diags); !got.IsNull() {
		t.Errorf("nil -> %v, want null list", got)
	}
	if got := StringListOrNull(ctx, []string{}, &diags); !got.IsNull() {
		t.Errorf("[] -> %v, want null list", got)
	}
	got := StringListOrNull(ctx, []string{"--a", "--b"}, &diags)
	if got.IsNull() || len(got.Elements()) != 2 || got.Elements()[0].(types.String).ValueString() != "--a" {
		t.Errorf(`["--a","--b"] -> %v, want an ordered two-element list`, got)
	}
	if diags.HasError() {
		t.Fatal(diags)
	}
}

func TestStringListRequestNullMeansNil(t *testing.T) {
	ctx := context.Background()
	var diags diag.Diagnostics
	if got := StringListRequest(ctx, types.ListNull(types.StringType), &diags); got != nil {
		t.Errorf("null list -> %v, want nil", got)
	}
	if got := StringListRequest(ctx, types.ListUnknown(types.StringType), &diags); got != nil {
		t.Errorf("unknown list -> %v, want nil", got)
	}
	list, _ := types.ListValueFrom(ctx, types.StringType, []string{"--a", "--b"})
	got := StringListRequest(ctx, list, &diags)
	if got == nil || len(*got) != 2 || (*got)[0] != "--a" || (*got)[1] != "--b" {
		t.Errorf("list -> %v, want &[--a --b]", got)
	}
}

// TestStringOrNull pins the rule that broke wave 3's first production
// round-trip: Dokploy stores "" for an optional string cleared through its
// UI, and null for one never set. Both must present as null, or Read
// disagrees with config forever.
func TestStringOrNull(t *testing.T) {
	empty, value := "", "set"
	for name, tc := range map[string]struct {
		in       *string
		wantNull bool
		want     string
	}{
		"nil pointer":  {nil, true, ""},
		"empty string": {&empty, true, ""},
		"real value":   {&value, false, "set"},
	} {
		t.Run(name, func(t *testing.T) {
			got := StringOrNull(tc.in)
			if got.IsNull() != tc.wantNull {
				t.Errorf("IsNull() = %v, want %v", got.IsNull(), tc.wantNull)
			}
			if !tc.wantNull && got.ValueString() != tc.want {
				t.Errorf("ValueString() = %q, want %q", got.ValueString(), tc.want)
			}
		})
	}
}

func TestStringOrKept(t *testing.T) {
	empty, old := "", "from the server"
	prior := types.StringValue("configured")
	for name, tc := range map[string]struct {
		server      *string
		prior, want types.String
	}{
		"v0.32.0 server keeps the prior value": {nil, prior, prior},
		"v0.32.0 server keeps a null":          {nil, types.StringNull(), types.StringNull()},
		"empty string keeps the prior value":   {&empty, prior, prior},
		"older server wins":                    {&old, prior, types.StringValue(old)},
		"older server fills an import":         {&old, types.StringNull(), types.StringValue(old)},
	} {
		if got := StringOrKept(tc.server, tc.prior); !got.Equal(tc.want) {
			t.Errorf("%s: StringOrKept() = %v, want %v", name, got, tc.want)
		}
	}
}

func TestServerGeneratedAppName(t *testing.T) {
	v := ServerGeneratedAppName()
	for name, value := range map[string]types.String{
		"null":    types.StringNull(),
		"unknown": types.StringUnknown(),
	} {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("app_name"), ConfigValue: value}, resp)
		if resp.Diagnostics.HasError() {
			t.Errorf("%s: unexpected error: %v", name, resp.Diagnostics)
		}
	}
	resp := &validator.StringResponse{}
	v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("app_name"), ConfigValue: types.StringValue("glitchtip")}, resp)
	if !resp.Diagnostics.HasError() {
		t.Fatal("a configured app_name must be rejected")
	}
	if got := resp.Diagnostics[0].Summary(); got != "Dokploy generates app_name" {
		t.Errorf("summary = %q", got)
	}
}

func TestAppNamePrefix(t *testing.T) {
	for in, want := range map[string]string{
		"glitchtip-app03-dfw-wr2oq7": "glitchtip-app03-dfw",
		"glitchtip-nffunj":           "glitchtip",
		"glitchtip":                  "glitchtip",
		"glitchtip-app03":            "glitchtip-app03",  // a five-character tail is not a suffix
		"glitchtip-ABCDEF":           "glitchtip-ABCDEF", // the server lowercases its suffix
		"compose-app-x7k2m9-abc123":  "compose-app-x7k2m9",
	} {
		if got := AppNamePrefix(in); got != want {
			t.Errorf("AppNamePrefix(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAppNamePrefixValidators(t *testing.T) {
	for value, ok := range map[string]bool{
		"glitchtip-app03-dfw":   true,
		"a.b_c-d1":              true,
		strings.Repeat("a", 56): true,
		"GlitchTip":             false,
		"bad prefix":            false,
		"":                      false,
		strings.Repeat("a", 57): false,
	} {
		resp := &validator.StringResponse{}
		for _, v := range AppNamePrefixValidators() {
			v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("app_name_prefix"), ConfigValue: types.StringValue(value)}, resp)
		}
		if resp.Diagnostics.HasError() == ok {
			t.Errorf("%q: valid = %v, want %v: %v", value, !resp.Diagnostics.HasError(), ok, resp.Diagnostics)
		}
	}
}

func TestAppNameSeed(t *testing.T) {
	name := types.StringValue("glitchtip")
	for label, tc := range map[string]struct {
		prefix types.String
		want   string
	}{
		"null":    {types.StringNull(), "glitchtip"},
		"unknown": {types.StringUnknown(), "glitchtip"},
		"set":     {types.StringValue("glitchtip-app03-dfw"), "glitchtip-app03-dfw"},
	} {
		if got := AppNameSeed(tc.prefix, name); got != tc.want {
			t.Errorf("%s: AppNameSeed = %q, want %q", label, got, tc.want)
		}
	}
}

// ApplyShare calls gitProvider.toggleShare only for a known value that
// differs from the server, and the body always carries the flag: an absent
// key stores false.
func TestApplyShare(t *testing.T) {
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/gitProvider.toggleShare" {
			t.Errorf("request = %s %s, want POST /api/gitProvider.toggleShare", r.Method, r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c, err := client.New(srv.URL, "test-key", false, "test")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var diags diag.Diagnostics

	gp := &client.GitProvider{GitProviderID: "gp1", SharedWithOrganization: true}
	for _, want := range []types.Bool{types.BoolNull(), types.BoolUnknown(), types.BoolValue(true)} {
		if ApplyShare(ctx, &diags, c, gp, want); !gp.SharedWithOrganization {
			t.Errorf("want %v: the flag changed to false", want)
		}
	}
	if len(bodies) != 0 {
		t.Fatalf("calls = %v, want none", bodies)
	}
	if ApplyShare(ctx, &diags, c, gp, types.BoolValue(false)); gp.SharedWithOrganization {
		t.Error("the flag is still true, want false")
	}
	if len(bodies) != 1 || bodies[0] != `{"gitProviderId":"gp1","sharedWithOrganization":false}` {
		t.Errorf("bodies = %v", bodies)
	}
	if diags.HasError() {
		t.Errorf("diags = %v", diags)
	}
}


func TestOnlyProviderAttributesChanged(t *testing.T) {
	objType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"name": tftypes.String, "status": tftypes.String, "deploy_on_change": tftypes.Bool,
	}}
	str := func(v any) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }
	unknown := str(tftypes.UnknownValue)
	obj := func(name, status tftypes.Value, deploy bool) tftypes.Value {
		return tftypes.NewValue(objType, map[string]tftypes.Value{
			"name": name, "status": status, "deploy_on_change": tftypes.NewValue(tftypes.Bool, deploy),
		})
	}
	state := obj(str("a"), str("done"), true)
	for _, tc := range []struct {
		desc         string
		plan, config tftypes.Value
		want         bool
	}{
		{"provider-only change", obj(str("a"), str("done"), false), obj(str("a"), str(nil), false), true},
		{"computed value unknown", obj(str("a"), unknown, false), obj(str("a"), str(nil), false), true},
		{"server attribute changed", obj(str("b"), str("done"), false), obj(str("b"), str(nil), false), false},
		{"configured value unknown", obj(unknown, str("done"), false), obj(unknown, str(nil), false), false},
	} {
		req := resource.UpdateRequest{
			Plan:   tfsdk.Plan{Raw: tc.plan},
			State:  tfsdk.State{Raw: state},
			Config: tfsdk.Config{Raw: tc.config},
		}
		got, err := OnlyProviderAttributesChanged(req, "deploy_on_change")
		if err != nil || got != tc.want {
			t.Errorf("%s: got %v, %v; want %v", tc.desc, got, err, tc.want)
		}
	}
}

func TestOnlyProviderAttributesChangedRejectsNonObject(t *testing.T) {
	obj := tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{}}, map[string]tftypes.Value{})
	bad := tftypes.NewValue(tftypes.String, "x")
	for desc, req := range map[string]resource.UpdateRequest{
		"plan":   {Plan: tfsdk.Plan{Raw: bad}, State: tfsdk.State{Raw: obj}, Config: tfsdk.Config{Raw: obj}},
		"state":  {Plan: tfsdk.Plan{Raw: obj}, State: tfsdk.State{Raw: bad}, Config: tfsdk.Config{Raw: obj}},
		"config": {Plan: tfsdk.Plan{Raw: obj}, State: tfsdk.State{Raw: obj}, Config: tfsdk.Config{Raw: bad}},
	} {
		if got, err := OnlyProviderAttributesChanged(req); err == nil || got {
			t.Errorf("%s: got %v, %v; want an error", desc, got, err)
		}
	}
}


// fakeReassigner records each project.reassign call and returns err.
type fakeReassigner struct {
	calls []client.ReassignRequest
	err   error
}

func (f *fakeReassigner) Reassign(_ context.Context, req client.ReassignRequest) error {
	f.calls = append(f.calls, req)
	return f.err
}

func TestApplyAssignment(t *testing.T) {
	u1, u2 := "u1", "u2"
	target := ServiceTarget("postgres", "pg1")
	cases := []struct {
		name             string
		planned, prior   types.String
		current          *string
		err              error
		want             types.String
		wantCall, wantEr bool
	}{
		{"create without the attribute takes the server value", types.StringUnknown(), types.StringNull(), &u1, nil, types.StringValue(u1), false, false},
		{"create with the creator sends nothing", types.StringValue(u1), types.StringNull(), &u1, nil, types.StringValue(u1), false, false},
		{"create with another user reassigns", types.StringValue(u2), types.StringNull(), &u1, nil, types.StringValue(u2), true, false},
		{"update without a change sends nothing", types.StringValue(u1), types.StringValue(u1), &u2, nil, types.StringValue(u1), false, false},
		{"update of a service with no assignee reassigns", types.StringValue(u2), types.StringNull(), nil, nil, types.StringValue(u2), true, false},
		{"a failed call keeps the server value", types.StringValue(u2), types.StringValue(u1), &u1, io.ErrUnexpectedEOF, types.StringValue(u1), true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeReassigner{err: tc.err}
			var diags diag.Diagnostics
			got := ApplyAssignment(context.Background(), &diags, f, tc.planned, tc.prior, tc.current, target)
			if !got.Equal(tc.want) {
				t.Errorf("got %s, want %s", got, tc.want)
			}
			if diags.HasError() != tc.wantEr {
				t.Errorf("diags = %v, want error %v", diags, tc.wantEr)
			}
			if (len(f.calls) == 1) != tc.wantCall || len(f.calls) > 1 {
				t.Fatalf("calls = %+v, want a call: %v", f.calls, tc.wantCall)
			}
			if tc.wantCall {
				c := f.calls[0]
				if c.UserID != tc.planned.ValueString() || len(c.Services) != 1 || c.Services[0] != (client.ReassignService{ID: "pg1", Type: "postgres"}) {
					t.Errorf("call = %+v", c)
				}
			}
		})
	}
}
