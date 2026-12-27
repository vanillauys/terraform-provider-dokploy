package provider

import (
	"context"
	"maps"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestProviderSchema(t *testing.T) {
	p := New("test")()

	metaResp := &fwprovider.MetadataResponse{}
	p.Metadata(context.Background(), fwprovider.MetadataRequest{}, metaResp)
	if metaResp.TypeName != "dokploy" {
		t.Fatalf("type name = %q, want dokploy", metaResp.TypeName)
	}

	schemaResp := &fwprovider.SchemaResponse{}
	p.Schema(context.Background(), fwprovider.SchemaRequest{}, schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("schema diagnostics: %v", schemaResp.Diagnostics)
	}
	for _, name := range []string{"endpoint", "api_key", "insecure", "headers"} {
		if _, ok := schemaResp.Schema.Attributes[name]; !ok {
			t.Errorf("schema missing attribute %q", name)
		}
	}
	for _, name := range []string{"api_key", "headers"} {
		if !schemaResp.Schema.Attributes[name].IsSensitive() {
			t.Errorf("%s must be sensitive", name)
		}
	}
}

func TestResolveHeaders(t *testing.T) {
	headers := func(v attr.Value) types.Map {
		return types.MapValueMust(types.StringType, map[string]attr.Value{"X-Name": v})
	}
	for _, tc := range []struct {
		name    string
		config  types.Map
		env     string
		want    map[string]string
		wantErr string
	}{
		{name: "unset", config: types.MapNull(types.StringType), want: map[string]string{}},
		{name: "config wins over env", config: headers(types.StringValue("cfg")), env: `{"X-Name":"env"}`, want: map[string]string{"X-Name": "cfg"}},
		{name: "empty config wins over env", config: types.MapValueMust(types.StringType, map[string]attr.Value{}), env: `{"X-Name":"env"}`, want: map[string]string{}},
		{name: "env fallback", config: types.MapNull(types.StringType), env: `{"X-Name":"env"}`, want: map[string]string{"X-Name": "env"}},
		{name: "env is not JSON", config: types.MapNull(types.StringType), env: "X-Name=s3cret", wantErr: "DOKPLOY_HEADERS"},
		{name: "env holds a number", config: types.MapNull(types.StringType), env: `{"X-Name":5}`, wantErr: "DOKPLOY_HEADERS"},
		{name: "null value", config: headers(types.StringNull()), wantErr: `"X-Name"`},
		{name: "unknown value", config: headers(types.StringUnknown()), wantErr: `"X-Name"`},
		{name: "unknown map", config: types.MapUnknown(types.StringType), wantErr: "known at plan time"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveHeaders(tc.config, func(string) string { return tc.env })
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) || strings.Contains(err.Error(), "s3cret") {
					t.Fatalf("err = %v, want %q and no secret", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveHeaders: %v", err)
			}
			if !maps.Equal(got, tc.want) {
				t.Errorf("headers = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestResolveConfig(t *testing.T) {
	env := map[string]string{
		"DOKPLOY_ENDPOINT": "https://env.example.com",
		"DOKPLOY_API_KEY":  "env-key",
	}
	getenv := func(k string) string { return env[k] }

	t.Run("explicit config wins over env", func(t *testing.T) {
		m := DokployProviderModel{
			Endpoint: types.StringValue("https://cfg.example.com"),
			ApiKey:   types.StringValue("cfg-key"),
			Insecure: types.BoolValue(true),
		}
		rc, missing := resolveConfig(m, getenv)
		if len(missing) != 0 {
			t.Fatalf("missing = %v", missing)
		}
		if rc.endpoint != "https://cfg.example.com" || rc.apiKey != "cfg-key" || !rc.insecure {
			t.Errorf("resolved = %+v", rc)
		}
	})

	t.Run("env fallback", func(t *testing.T) {
		rc, missing := resolveConfig(DokployProviderModel{}, getenv)
		if len(missing) != 0 {
			t.Fatalf("missing = %v", missing)
		}
		if rc.endpoint != "https://env.example.com" || rc.apiKey != "env-key" || rc.insecure {
			t.Errorf("resolved = %+v", rc)
		}
	})

	t.Run("missing everything reported", func(t *testing.T) {
		_, missing := resolveConfig(DokployProviderModel{}, func(string) string { return "" })
		if len(missing) != 2 {
			t.Fatalf("missing = %v, want 2 entries", missing)
		}
	})
}
