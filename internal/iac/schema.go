package iac

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/glincker/levelrail/internal/spec"
)

//go:embed schema/resources.schema.json
var resourcesSchema []byte

var extraPropRe = regexp.MustCompile(`^additional properties '([^']+)'`)

const schemaID = "https://glinr.com/levelrail/schema/resources.json"

var secretRefEnv = map[string]any{
	"type":                 "object",
	"required":             []any{"secretRef"},
	"additionalProperties": false,
	"properties": map[string]any{
		"secretRef": map[string]any{"oneOf": []any{
			map[string]any{"type": "string", "minLength": 1},
			map[string]any{
				"type": "object", "required": []any{"path", "key"}, "additionalProperties": false,
				"description": "A value in a named secret connection, read at container create.",
				"properties": map[string]any{
					"connection": map[string]any{"type": "string", "minLength": 1},
					"conn":       map[string]any{"type": "string", "minLength": 1},
					"path":       map[string]any{"type": "string", "minLength": 1},
					"key":        map[string]any{"type": "string", "minLength": 1},
					"version":    map[string]any{"type": "integer", "minimum": 1},
				},
			},
		}},
		"existing": map[string]any{"type": "boolean", "description": "The secret is already in the store; apply checks it exists and never writes or deletes it."},
	},
}

// fromRefEnv is { from: { database, field } }: the value is resolved by the
// control plane at container create and never appears in a document.
var fromRefEnv = map[string]any{
	"type":                 "object",
	"required":             []any{"from"},
	"additionalProperties": false,
	"properties": map[string]any{"from": map[string]any{
		"type":                 "object",
		"required":             []any{"database"},
		"additionalProperties": false,
		"properties": map[string]any{
			"database": map[string]any{"type": "string", "pattern": "^[a-z][a-z0-9-]*$"},
			"field":    map[string]any{"enum": []any{"url", "direct_url", "read_url", "read_host", "read_port", "host", "port", "username", "password", "database", "tls_ca"}},
		},
	}},
}

var (
	mergedOnce sync.Once
	mergedJSON []byte
	mergedErr  error

	compiledOnce sync.Once
	compiled     *jsonschema.Schema
	compiledErr  error
)

// SchemaJSON returns the published JSON Schema: the resource envelope schema
// with the app.yaml schema definitions merged in unchanged, except that an
// env value may also be a { secretRef } or a { from: { database, field } } object.
func SchemaJSON() ([]byte, error) {
	mergedOnce.Do(func() { mergedJSON, mergedErr = buildSchema() })
	return bytes.Clone(mergedJSON), mergedErr
}

func buildSchema() ([]byte, error) {
	var own, app map[string]any
	if err := json.Unmarshal(resourcesSchema, &own); err != nil {
		return nil, fmt.Errorf("iac: parse resource schema: %w", err)
	}
	raw, err := spec.SchemaJSON()
	if err != nil {
		return nil, fmt.Errorf("iac: read app schema: %w", err)
	}
	if err := json.Unmarshal(raw, &app); err != nil {
		return nil, fmt.Errorf("iac: parse app schema: %w", err)
	}
	defs, _ := own["$defs"].(map[string]any)
	appDefs, _ := app["$defs"].(map[string]any)
	for name, def := range appDefs {
		if _, clash := defs[name]; clash {
			return nil, fmt.Errorf("iac: schema definition %q clashes with the app schema", name)
		}
		defs[name] = def
	}
	extendEgress(defs)
	env, _ := defs["envValue"].(map[string]any)
	oneOf, _ := env["oneOf"].([]any)
	env["oneOf"] = append(oneOf, secretRefEnv, fromRefEnv)
	out, err := json.MarshalIndent(own, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("iac: encode merged schema: %w", err)
	}
	return append(out, '\n'), nil
}

// extendEgress adds what only resource files can say: port ranges, and open as the explicit clear.
func extendEgress(defs map[string]any) {
	props := func(def string) map[string]any {
		d, _ := defs[def].(map[string]any)
		p, _ := d["properties"].(map[string]any)
		return p
	}
	if mode, _ := props("egress")["mode"].(map[string]any); mode != nil {
		mode["enum"] = []any{spec.EgressModeAllowlist, egressModeOpen}
		mode["description"] = "allowlist permits only the listed destinations; open removes the app's policy. Omit the block to leave it unmanaged."
	}
	if p := props("egressAllow"); p != nil {
		p["port_end"] = map[string]any{"type": "integer", "minimum": 1, "maximum": 65535, "description": "Closes a port range starting at port."}
	}
}

func compiledSchema() (*jsonschema.Schema, error) {
	compiledOnce.Do(func() {
		raw, err := SchemaJSON()
		if err != nil {
			compiledErr = err
			return
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			compiledErr = fmt.Errorf("iac: parse schema: %w", err)
			return
		}
		c := jsonschema.NewCompiler()
		if err := c.AddResource(schemaID, doc); err != nil {
			compiledErr = fmt.Errorf("iac: add schema: %w", err)
			return
		}
		compiled, compiledErr = c.Compile(schemaID)
	})
	return compiled, compiledErr
}

// schemaIssues validates one document against the schema and maps each
// violation back to a source line.
func schemaIssues(d *Document) ([]Issue, error) {
	sch, err := compiledSchema()
	if err != nil {
		return nil, err
	}
	var generic any
	if err := d.Root.Decode(&generic); err != nil {
		return nil, fmt.Errorf("iac: decode yaml: %w", err)
	}
	raw, err := json.Marshal(generic)
	if err != nil {
		return nil, fmt.Errorf("iac: convert to json: %w", err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("iac: re-parse json: %w", err)
	}
	verr := sch.Validate(inst)
	if verr == nil {
		return nil, nil
	}
	var ve *jsonschema.ValidationError
	if !errors.As(verr, &ve) {
		return nil, fmt.Errorf("iac: schema validation: %w", verr)
	}
	var issues []Issue
	seen := map[string]bool{}
	var walk func(u jsonschema.OutputUnit)
	walk = func(u jsonschema.OutputUnit) {
		if u.Error != nil && len(u.Errors) == 0 {
			path := strings.Trim(strings.ReplaceAll(u.InstanceLocation, "/", "."), ".")
			msg, code := u.Error.String(), ""
			if m := extraPropRe.FindStringSubmatch(msg); m != nil {
				path += "." + m[1]
				msg = fmt.Sprintf("unknown field %q: it is not part of the %s schema; check the spelling or remove it", m[1], d.Kind)
				code = CodeSchemaUnknownField
			} else if path == "version" {
				msg = fmt.Sprintf("schema version is not supported: this server reads version %d only; set version: %d", SchemaVersion, SchemaVersion)
				code = CodeSchemaVersionUnsupported
			}
			if !seen[path+"|"+msg] {
				seen[path+"|"+msg] = true
				issues = append(issues, Issue{File: d.File, Path: path, Line: lineFor(d.Root, strings.Split(path, ".")), Message: msg, Code: code})
			}
		}
		for _, c := range u.Errors {
			walk(c)
		}
	}
	walk(*ve.DetailedOutput())
	return issues, nil
}

// Kind stability levels published in the schema as x-stability.
const (
	StabilityStable = "stable"
	StabilityBeta   = "beta"
)

// KindStability returns the declared stability of a kind; an unlisted kind is stable.
func KindStability(k Kind) string {
	var own struct {
		Stability map[string]string `json:"x-stability"`
	}
	if err := json.Unmarshal(resourcesSchema, &own); err != nil {
		return StabilityStable
	}
	if v, ok := own.Stability[string(k)]; ok {
		return v
	}
	return StabilityStable
}
