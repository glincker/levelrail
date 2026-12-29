package main

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// abilityScope maps the Ability constant names parsed from routes*.go to the
// token ability strings an operator sees (internal/api/abilities.go).
var abilityScope = map[string]string{
	"AbilityRead":           "read",
	"AbilityReadSensitive":  "read:sensitive",
	"AbilityWrite":          "write",
	"AbilityWriteSensitive": "write:sensitive",
	"AbilityDeploy":         "deploy",
	"AbilityRoot":           "root",
}

var regPathParam = regexp.MustCompile(`\{([A-Za-z0-9_]+)(?:\.\.\.)?\}`)

// pagedRoutes lists the GET routes that honor limit and offset (internal/api/paging.go,
// apps_list.go). Add a route here when it starts paging.
// intQueryParams names the optional integer query parameter a route reads.
var intQueryParams = map[string]string{
	"POST /api/v1/apps/{name}/exec":    "replica",
	"GET /api/v1/apps/{name}/terminal": "replica",
}

var pagedRoutes = map[string]bool{
	"GET /api/v1/apps":                true,
	"GET /api/v1/system/orphans":      true,
	"GET /api/v1/storage/orphans":     true,
	"GET /api/v1/sleep":               true,
	"GET /api/v1/apps/sleep/overview": true,
	"GET /api/v1/tags/{id}/apps":      true,
	"GET /api/v1/previews":            true,
	"GET /api/v1/auth/passkeys":       true,
}

func paramRef(name string) map[string]any {
	return map[string]any{"$ref": "#/components/parameters/" + name}
}

type brandInfo struct {
	Name         string `yaml:"name"`
	SupportEmail string `yaml:"support_email"`
	DocsURL      string `yaml:"docs_url"`
}

func loadBrand(path string) (brandInfo, error) {
	var b brandInfo
	raw, err := os.ReadFile(path) //nolint:gosec // developer tool
	if err != nil {
		return b, fmt.Errorf("read brand file: %w", err)
	}
	if err := yaml.Unmarshal(raw, &b); err != nil {
		return b, fmt.Errorf("parse brand file: %w", err)
	}
	return b, nil
}

func humanizeHandler(h string) string {
	rs := []rune(strings.TrimPrefix(h, "handle"))
	var out []rune
	for i, r := range rs {
		if i > 0 && unicode.IsUpper(r) && (unicode.IsLower(rs[i-1]) || (i+1 < len(rs) && unicode.IsLower(rs[i+1]))) {
			out = append(out, ' ')
		}
		out = append(out, r)
	}
	return strings.TrimSpace(string(out))
}

func firstSentence(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, ". "); i > 0 {
		return s[:i+1]
	}
	return s
}

func slug(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func errorRef() map[string]any {
	return map[string]any{"$ref": "#/components/schemas/Error"}
}

var errorCodeLine = regexp.MustCompile(`\{Code: "([a-z0-9_]+)"`)

// registeredErrorCodes reads the code list gen-errorcodes writes, so the enum cannot drift from it.
func registeredErrorCodes() []string {
	for _, p := range []string{"cmd/levelrail-cli/error_codes_gen.go", "../../cmd/levelrail-cli/error_codes_gen.go"} {
		raw, err := os.ReadFile(p) //nolint:gosec // developer tool reading a repo file
		if err != nil {
			continue
		}
		var out []string
		for _, m := range errorCodeLine.FindAllStringSubmatch(string(raw), -1) {
			out = append(out, m[1])
		}
		sort.Strings(out)
		return out
	}
	return nil
}

func errorSchema() map[string]any {
	code := map[string]any{"type": "string", "description": "Stable machine readable code."}
	if codes := registeredErrorCodes(); len(codes) > 0 {
		code["enum"] = codes
	}
	return map[string]any{
		"type":     "object",
		"required": []string{"error", "code"},
		"properties": map[string]any{
			"error":      map[string]any{"type": "string", "description": "Human readable message."},
			"code":       code,
			"message":    map[string]any{"type": "string", "description": "Same text as error on classified failures."},
			"fix":        map[string]any{"type": "object", "description": "Suggested remedy on classified failures.", "properties": map[string]any{"id": map[string]any{"type": "string"}, "label": map[string]any{"type": "string", "description": "What the fix does, in words."}, "command": map[string]any{"type": "string", "description": "CLI command for the fix, when there is one."}}},
			"request_id": map[string]any{"type": "string", "description": "Correlation id, equal to the X-Request-Id response header."},
		},
	}
}

func jsonContent(schema any) map[string]any {
	return map[string]any{"application/json": map[string]any{"schema": schema}}
}

// genOpenAPI31 renders a valid OpenAPI 3.1 document from the parsed route
// table. It describes methods, paths, path parameters, required token
// ability and tags only: request and response bodies are left generic
// because the route table does not carry schemas.
func genOpenAPI31(routes []route, groups map[string]string, brand brandInfo) ([]byte, error) {
	sorted := make([]route, len(routes))
	copy(sorted, routes)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].path != sorted[j].path {
			return sorted[i].path < sorted[j].path
		}
		return sorted[i].method < sorted[j].method
	})

	resp := loadResponseSchemas()
	paths := map[string]map[string]any{}
	usedIDs := map[string]bool{}
	tagSet := map[string]bool{}

	for _, r := range sorted {
		op := map[string]any{}
		group := groups[r.key()]
		if group != "" {
			op["tags"] = []string{group}
			tagSet[group] = true
		}

		summary := firstSentence(r.description)
		if summary == "" {
			summary = humanizeHandler(r.handler)
		}
		if summary == "" {
			summary = r.method + " " + r.path
		}
		op["summary"] = summary
		if strings.HasPrefix(strings.TrimSpace(r.description), "Deprecated") {
			op["deprecated"] = true
		}

		id := r.handler
		if id == "" || usedIDs[id] {
			id = strings.TrimPrefix(id, "handle") + strings.ToUpper(r.method[:1]) + strings.ToLower(r.method[1:]) + slug(r.path)
		}
		usedIDs[id] = true
		op["operationId"] = id

		desc := strings.TrimSpace(r.description)
		responses := map[string]any{
			"200":     map[string]any{"description": "Successful response. The body shape is not described in this document.", "content": jsonContent(map[string]any{})},
			"4XX":     map[string]any{"description": "Client error.", "content": jsonContent(errorRef())},
			"5XX":     map[string]any{"description": "Server error.", "content": jsonContent(errorRef())},
			"default": map[string]any{"description": "Error response.", "content": jsonContent(errorRef())},
		}
		if rs, ok := resp.Responses[r.key()]; ok {
			responses["200"] = map[string]any{"description": "Successful response.", "content": jsonContent(rs)}
		}
		switch scope, ok := abilityScope[r.ability]; {
		case ok:
			op["security"] = []map[string][]string{{"bearerAuth": {scope}}}
			op["x-required-ability"] = scope
			desc = strings.TrimSpace(desc + "\n\nRequires the `" + scope + "` ability.")
			responses["401"] = map[string]any{"description": "Missing or invalid credentials.", "content": jsonContent(errorRef())}
			responses["403"] = map[string]any{"description": "The token lacks the required ability.", "content": jsonContent(errorRef())}
		case r.ability == "Session":
			op["security"] = []map[string][]string{{"sessionAuth": {}}}
			op["x-required-ability"] = "session"
			desc = strings.TrimSpace(desc + "\n\nRequires a signed-in dashboard session.")
			responses["401"] = map[string]any{"description": "Not signed in.", "content": jsonContent(errorRef())}
		default:
			op["security"] = []map[string][]string{}
			desc = strings.TrimSpace(desc + "\n\nNo authentication required.")
		}
		op["description"] = desc
		op["responses"] = responses

		var params []map[string]any
		for _, m := range regPathParam.FindAllStringSubmatch(r.path, -1) {
			params = append(params, map[string]any{
				"name": m[1], "in": "path", "required": true, "schema": map[string]any{"type": "string"},
			})
		}
		if pagedRoutes[r.key()] {
			params = append(params, paramRef("Limit"), paramRef("Offset"))
		}
		if name, ok := intQueryParams[r.key()]; ok {
			params = append(params, map[string]any{
				"name": name, "in": "query", "required": false, "schema": map[string]any{"type": "integer", "minimum": 0},
			})
		}
		if r.idempotent {
			params = append(params, paramRef("IdempotencyKey"))
		}
		if len(params) > 0 {
			op["parameters"] = params
		}

		switch r.method {
		case "POST", "PUT", "PATCH":
			var body any = map[string]any{"type": "object", "additionalProperties": true}
			if typed, ok := resp.Requests[r.key()]; ok {
				body = typed
			}
			op["requestBody"] = map[string]any{"required": false, "content": jsonContent(body)}
		}

		cleanPath := regPathParam.ReplaceAllString(r.path, "{$1}")
		if paths[cleanPath] == nil {
			paths[cleanPath] = map[string]any{}
		}
		paths[cleanPath][strings.ToLower(r.method)] = op
	}

	tags := make([]map[string]string, 0, len(tagSet))
	names := make([]string, 0, len(tagSet))
	for t := range tagSet {
		names = append(names, t)
	}
	sort.Strings(names)
	for _, t := range names {
		tags = append(tags, map[string]string{"name": t, "description": "Routes in the " + t + " group."})
	}

	schemas := map[string]any{"Error": errorSchema()}
	for k, v := range resp.Components {
		schemas[k] = v
	}

	doc := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":   brand.Name + " control plane API",
			"version": "v1",
			"description": "HTTP API of a self-hosted " + brand.Name + " control plane, generated from its route registrations. " +
				"It lists every route with its method, path, path parameters and required token ability. " +
				"Response bodies of the most used read routes are described, other bodies are left generic. " +
				"Every instance also serves a route table at GET /api/v1/openapi.json.",
			"license": map[string]any{"name": "Apache 2.0", "identifier": "Apache-2.0"},
			"contact": map[string]any{"name": brand.Name, "email": brand.SupportEmail, "url": brand.DocsURL},
		},
		"servers": []map[string]any{{
			"url":         "https://{host}",
			"description": "Your own control plane. There is no hosted API.",
			"variables":   map[string]any{"host": map[string]any{"default": "control-plane.example.com"}},
		}},
		"tags":  tags,
		"paths": paths,
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"bearerAuth": map[string]any{
					"type": "http", "scheme": "bearer",
					"description": "API token created under Settings, API tokens. Each token carries abilities: read, read:sensitive, write, write:sensitive, deploy and root.",
				},
				"sessionAuth": map[string]any{
					"type": "apiKey", "in": "cookie", "name": "session_token",
					"description": "Dashboard session cookie, set after signing in.",
				},
			},
			"parameters": map[string]any{
				"Limit": map[string]any{
					"name": "limit", "in": "query", "required": false,
					"description": "Maximum items to return. Capped at 500.",
					"schema":      map[string]any{"type": "integer", "minimum": 1, "maximum": 500},
				},
				"Offset": map[string]any{
					"name": "offset", "in": "query", "required": false,
					"description": "Items to skip before the first returned item.",
					"schema":      map[string]any{"type": "integer", "minimum": 0},
				},
				"IdempotencyKey": map[string]any{
					"name": "Idempotency-Key", "in": "header", "required": false,
					"description": "Client chosen key, at most 255 characters. A retry with the same key and body from the same caller replays the first response for 24 hours instead of repeating the action. Reusing a key with a different body returns 422.",
					"schema":      map[string]any{"type": "string", "maxLength": 255},
				},
			},
			"schemas": schemas,
		},
	}

	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal openapi document: %w", err)
	}
	return append(out, '\n'), nil
}

// responseSchemas is the checked-in output of internal/api's schema test, so
// this generator needs no import of internal/api.
type responseSchemas struct {
	Requests   map[string]any            `json:"requests"`
	Responses  map[string]map[string]any `json:"responses"`
	Components map[string]any            `json:"components"`
}

func loadResponseSchemas() responseSchemas {
	var out responseSchemas
	// Tests run from the package dir, the generator from the repo root.
	raw, err := os.ReadFile("internal/api/openapi_response_schemas.json")
	if err != nil {
		raw, err = os.ReadFile("../../internal/api/openapi_response_schemas.json")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "read response schemas:", err)
		os.Exit(1)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		fmt.Fprintln(os.Stderr, "parse response schemas:", err)
		os.Exit(1)
	}
	return out
}
