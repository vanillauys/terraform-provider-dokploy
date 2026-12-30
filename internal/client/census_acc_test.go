package client

import (
	"encoding/json"
	"flag"
	"os"
	"path"
	"reflect"
	"slices"
	"testing"
)

var updateCensus = flag.Bool("update", false, "rewrite testdata/endpoint-fields.json from the rig")

// TestAccCensus_matchesServer compares testdata/endpoint-fields.json with the
// OpenAPI document of the rig. The unit tests compare the request structs
// with that file, so the two together compare the provider with the server.
func TestAccCensus_matchesServer(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	c, err := New(os.Getenv("DOKPLOY_ENDPOINT"), os.Getenv("DOKPLOY_API_KEY"), false, "acctest")
	if err != nil {
		t.Fatal(err)
	}
	served := servedEndpointFields(t, c)

	if *updateCensus {
		raw, err := json.MarshalIndent(served, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("testdata/endpoint-fields.json", raw, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}

	snapshot := loadEndpointFields(t)
	for name, want := range snapshot {
		if got, ok := served[name]; !ok {
			t.Errorf("%s: in the snapshot, but the server does not have it", name)
		} else if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the server accepts %v, the snapshot has %v", name, got, want)
		}
	}
	for name := range served {
		if _, ok := snapshot[name]; !ok {
			t.Errorf("%s: on the server, but not in the snapshot", name)
		}
	}
}

func servedEndpointFields(t *testing.T, c *Client) map[string]endpointFields {
	t.Helper()
	var doc struct {
		Result struct {
			Data struct {
				JSON struct {
					Paths map[string]map[string]struct {
						RequestBody struct {
							Content map[string]struct {
								Schema struct {
									Properties map[string]json.RawMessage `json:"properties"`
									Required   []string                   `json:"required"`
								} `json:"schema"`
							} `json:"content"`
						} `json:"requestBody"`
					} `json:"paths"`
				} `json:"json"`
			} `json:"data"`
		} `json:"result"`
	}
	if err := c.Get(t.Context(), "/trpc/settings.getOpenApiDocument", nil, &doc); err != nil {
		t.Fatalf("reading the OpenAPI document of the rig: %v", err)
	}
	served := map[string]endpointFields{}
	for route, operations := range doc.Result.Data.JSON.Paths {
		for _, operation := range operations {
			schema := operation.RequestBody.Content["application/json"].Schema
			if len(schema.Properties) == 0 {
				continue
			}
			entry := endpointFields{Fields: []string{}, Required: append([]string{}, schema.Required...)}
			for field := range schema.Properties {
				entry.Fields = append(entry.Fields, field)
			}
			slices.Sort(entry.Fields)
			slices.Sort(entry.Required)
			served[path.Base(route)] = entry
		}
	}
	return served
}
