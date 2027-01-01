package database

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vanillauys/terraform-provider-dokploy/internal/client"
)

// TestCheckCredentialsCreatable pins the carry item C3 fix: an explicit
// empty string on a Computed credential attribute must be rejected at
// CREATE (it collapses to the same wire request as leaving the attribute
// unset, but Terraform's plan promises "" while the server actually
// generates a real value — "Provider produced inconsistent result after
// apply"), while an Unknown value (the normal "let the server generate
// one" case, and what a Null value also produces) must pass through
// untouched.
func TestCheckCredentialsCreatable(t *testing.T) {
	k := Kind{
		CredentialAttrs: []CredentialAttr{
			{TFName: "database_name", Required: true}, // not Computed: never checked
			{TFName: "database_root_password", Computed: true},
		},
	}

	t.Run("Unknown Computed credential passes (server will generate one)", func(t *testing.T) {
		plan := genericModel{Credentials: map[string]types.String{
			"database_name":          types.StringValue("acc"),
			"database_root_password": types.StringUnknown(),
		}}
		resp := &resource.CreateResponse{}
		if !checkCredentialsCreatable(k, plan, resp) {
			t.Errorf("Unknown value must be creatable; diagnostics = %v", resp.Diagnostics)
		}
		if resp.Diagnostics.HasError() {
			t.Errorf("unexpected diagnostics: %v", resp.Diagnostics)
		}
	})

	t.Run("Null Computed credential passes", func(t *testing.T) {
		plan := genericModel{Credentials: map[string]types.String{
			"database_name":          types.StringValue("acc"),
			"database_root_password": types.StringNull(),
		}}
		resp := &resource.CreateResponse{}
		if !checkCredentialsCreatable(k, plan, resp) {
			t.Errorf("Null value must be creatable; diagnostics = %v", resp.Diagnostics)
		}
	})

	t.Run("known non-empty Computed credential passes", func(t *testing.T) {
		plan := genericModel{Credentials: map[string]types.String{
			"database_name":          types.StringValue("acc"),
			"database_root_password": types.StringValue("myrootpw123"),
		}}
		resp := &resource.CreateResponse{}
		if !checkCredentialsCreatable(k, plan, resp) {
			t.Errorf("a real value must be creatable; diagnostics = %v", resp.Diagnostics)
		}
	})

	t.Run("known empty string Computed credential is rejected", func(t *testing.T) {
		plan := genericModel{Credentials: map[string]types.String{
			"database_name":          types.StringValue("acc"),
			"database_root_password": types.StringValue(""),
		}}
		resp := &resource.CreateResponse{}
		if checkCredentialsCreatable(k, plan, resp) {
			t.Error("an explicit empty string must be rejected, not silently accepted")
		}
		if !resp.Diagnostics.HasError() {
			t.Error("expected an error diagnostic")
		}
	})

	t.Run("a Required (non-Computed) attribute is never checked, even if empty", func(t *testing.T) {
		plan := genericModel{Credentials: map[string]types.String{
			"database_name":          types.StringValue(""),
			"database_root_password": types.StringUnknown(),
		}}
		resp := &resource.CreateResponse{}
		if !checkCredentialsCreatable(k, plan, resp) {
			t.Errorf("only Computed attrs are this function's concern; diagnostics = %v", resp.Diagnostics)
		}
	})
}

// TestPasswordChanges pins which passwords an update changes inside the
// database: a new plain value, a new version of a companion, and nothing
// when both stay the same.
func TestPasswordChanges(t *testing.T) {
	str, ver, null := types.StringValue, types.Int64Value, types.StringNull()
	model := func(pw, pwWo types.String, pwVer types.Int64, root types.String) genericModel {
		return genericModel{
			DatabasePassword: pw, DatabasePasswordWo: pwWo, DatabasePasswordWoVersion: pwVer,
			Credentials:          map[string]types.String{"database_root_password": root},
			CredentialsWo:        map[string]types.String{"database_root_password": null},
			CredentialWoVersions: map[string]types.Int64{"database_root_password": types.Int64Null()},
		}
	}
	none := types.Int64Null()
	for name, tc := range map[string]struct {
		plan, state genericModel
		want        []passwordChange
	}{
		"nothing changed":        {model(str("a"), null, none, str("r")), model(str("a"), null, none, str("r")), nil},
		"new plain values":       {model(str("b"), null, none, str("s")), model(str("a"), null, none, str("r")), []passwordChange{{"database_password", "b"}, {"database_root_password", "s"}}},
		"generated root is kept": {model(str("a"), null, none, types.StringUnknown()), model(str("a"), null, none, str("r")), nil},
		"empty root password":    {model(str("a"), null, none, str("")), model(str("a"), null, none, str("r")), nil},
		"same companion version": {model(null, str("b"), ver(1), str("r")), model(null, null, ver(1), str("r")), nil},
		"new companion version":  {model(null, str("b"), ver(2), str("r")), model(null, null, ver(1), str("r")), []passwordChange{{"database_password", "b"}}},
		"plain to companion":     {model(null, str("b"), ver(1), str("r")), model(str("a"), null, none, str("r")), []passwordChange{{"database_password", "b"}}},
	} {
		if got := passwordChanges(MysqlKind(nil), tc.plan, tc.state); !slices.Equal(got, tc.want) {
			t.Errorf("%s: passwordChanges = %v, want %v", name, got, tc.want)
		}
	}
	if got := passwordChanges(RedisKind(nil), model(str("b"), null, none, null), model(str("a"), null, none, null)); got != nil {
		t.Errorf("redis: passwordChanges = %v, want none: a deploy applies its password", got)
	}
}

// TestChangePasswords pins the two failures: no container gives a warning, so
// that the update can store the password, and each other error stops the
// update without a password in the text.
func TestChangePasswords(t *testing.T) {
	run := func(err error) diag.Diagnostics {
		var diags diag.Diagnostics
		r := &genericResource{kind: Kind{HumanName: "MySQL", Client: KindClient{
			ChangePassword: func(context.Context, string, string, string) error { return err },
			Get:            func(context.Context, string) (*Object, error) { return &Object{ApplicationStatus: "idle"}, nil },
		}}}
		changed := r.changePasswords(context.Background(), "db1", []passwordChange{{"database_password", "new-secret"}}, &diags)
		if (len(changed) == 1) != (err == nil) {
			t.Errorf("error %v: changed = %v, want the name only after a success", err, changed)
		}
		return diags
	}
	if diags := run(nil); len(diags) != 0 {
		t.Errorf("success: diagnostics = %v, want none", diags)
	}
	if diags := run(fmt.Errorf("%w: detail", client.ErrNoRunningContainer)); diags.HasError() || diags.WarningsCount() != 1 {
		t.Errorf("no container: diagnostics = %v, want one warning", diags)
	}
	diags := run(errors.New("Command failed: docker exec 1f mysql -u root -pold\\#secret -e \"... 'new-secret'\"\nERROR 1045: near 'new-secret'"))
	if !diags.HasError() {
		t.Fatal("other error: want an error diagnostic")
	}
	detail := diags.Errors()[0].Detail()
	if strings.Contains(detail, "secret") || !strings.Contains(detail, "ERROR 1045") {
		t.Errorf("detail = %q, want the server error without a password", detail)
	}
}

// TestChangePasswordRetry pins when a failed change tries again: while the
// database starts, and for a maximum of passwordRetryTimeout. The fake clock
// of synctest makes the waits instant.
func TestChangePasswordRetry(t *testing.T) {
	noContainer := fmt.Errorf("%w: detail", client.ErrNoRunningContainer)
	notReady := fmt.Errorf("%w: detail", client.ErrDatabaseNotReady)
	denied := errors.New("ERROR 1045")
	for _, tc := range []struct {
		name, status string
		replies      []error // the last one repeats
		want         error
		wait         time.Duration
	}{
		{"swap after a deploy", "done", []error{noContainer, notReady, nil}, nil, 2 * passwordRetryInterval},
		{"deploy in progress", "running", []error{noContainer, nil}, nil, passwordRetryInterval},
		{"stopped", "idle", []error{noContainer}, client.ErrNoRunningContainer, 0},
		{"failed deploy", "error", []error{noContainer}, client.ErrNoRunningContainer, 0},
		{"access denied", "done", []error{denied}, denied, 0},
		{"access denied after the start", "done", []error{notReady, denied}, denied, passwordRetryInterval},
		{"never ready", "done", []error{notReady}, client.ErrDatabaseNotReady, passwordRetryTimeout + passwordRetryInterval},
		{"no replicas", "done", []error{noContainer}, client.ErrNoRunningContainer, passwordRetryTimeout + passwordRetryInterval},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				calls := 0
				r := &genericResource{kind: Kind{Client: KindClient{
					ChangePassword: func(context.Context, string, string, string) error {
						calls++
						return tc.replies[min(calls, len(tc.replies))-1]
					},
					Get: func(context.Context, string) (*Object, error) { return &Object{ApplicationStatus: tc.status}, nil },
				}}}
				start := time.Now()
				err := r.changePassword(t.Context(), "db1", passwordChange{"database_password", "new"})
				if !errors.Is(err, tc.want) {
					t.Errorf("error = %v, want %v", err, tc.want)
				}
				if got := time.Since(start); got != tc.wait {
					t.Errorf("waited %s, want %s", got, tc.wait)
				}
			})
		})
	}
}
