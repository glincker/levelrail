package api

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"reflect"
	"sort"
	"testing"

	"github.com/glincker/levelrail/internal/openapischema"
)

var updateResponseSchemas = flag.Bool("update-response-schemas", false, "rewrite openapi_response_schemas.json")

const responseSchemasFile = "openapi_response_schemas.json"

func TestOpenAPIResponseSchemasFile(t *testing.T) {
	types := OpenAPIResponseTypes()
	keys := make([]string, 0, len(types))
	for k := range types {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	b := openapischema.New()
	responses := map[string]any{}
	for _, k := range keys {
		responses[k] = b.Schema(reflect.TypeOf(types[k]))
	}
	requests := map[string]any{}
	requestTypes := OpenAPIRequestTypes()
	keys = keys[:0]
	for k := range requestTypes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		requests[k] = b.Schema(reflect.TypeOf(requestTypes[k]))
	}
	got, err := json.MarshalIndent(map[string]any{"requests": requests, "responses": responses, "components": b.Components}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if *updateResponseSchemas {
		if err := os.WriteFile(responseSchemasFile, got, 0o644); err != nil { //nolint:gosec // fixed in-repo generated file
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(responseSchemasFile)
	if err != nil || !bytes.Equal(want, got) {
		t.Fatalf("%s is stale: run go test ./internal/api -run OpenAPIResponseSchemasFile -update-response-schemas", responseSchemasFile)
	}
}
