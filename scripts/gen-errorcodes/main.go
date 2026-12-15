// Command gen-errorcodes writes cmd/levelrail-cli/error_codes_gen.go: every
// stable error code the server can send, read from the code registries with
// the AST so the offline `explain` verb cannot drift from them. The same list
// also feeds the SDK error code constants and sdk/fixtures/error-codes.json.
// With --check it writes nothing and exits 1 when any committed file is stale.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
)

const (
	iacSrc     = "internal/iac/codes.go"
	failureSrc = "internal/failure/classes.go"
	apiSrc     = "internal/api/errclass.go"
	outRel     = "cmd/levelrail-cli/error_codes_gen.go"
)

// Every file the generator owns, relative to the repo root.
const (
	fixtureRel = "sdk/fixtures/error-codes.json"
	goSDKRel   = "sdk/go/levelrail/error_codes_gen.go"
	tsSDKRel   = "sdk/typescript/src/errorCodes.gen.ts"
	pySDKRel   = "sdk/python/levelrail/error_codes.py"
)

type entry struct {
	Code, Source, Why, Fix string
}

func main() {
	check := flag.Bool("check", false, "write nothing, exit 1 when a committed file is stale")
	flag.Parse()
	files, err := render()
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen-errorcodes:", err)
		os.Exit(2)
	}
	stale := false
	for _, rel := range sortedKeys(files) {
		body := files[rel]
		if *check {
			cur, _ := os.ReadFile(rel) //nolint:gosec // fixed repo-relative output path
			if !bytes.Equal(cur, body) {
				fmt.Fprintf(os.Stderr, "gen-errorcodes: %s is stale, run: go run ./scripts/gen-errorcodes\n", rel)
				stale = true
			}
			continue
		}
		if err := os.WriteFile(rel, body, 0o644); err != nil { //nolint:gosec // generated source file
			fmt.Fprintln(os.Stderr, "gen-errorcodes:", err)
			os.Exit(2)
		}
	}
	if stale {
		os.Exit(1)
	}
}

func sortedKeys(m map[string][]byte) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// transportCodes are codes the API sends outside the typed error registry, which the SDK
// helpers need to name (for example the step-up gate and the generic status defaults).
var transportCodes = []codeFact{
	{Code: "unauthorized", Status: 401, Summary: "The token is missing, expired or invalid."},
	{Code: "forbidden", Status: 403, Summary: "The token is valid but may not do this."},
	{Code: "not_found", Status: 404, Summary: "The resource does not exist or is not visible to this token."},
	{Code: "conflict", Status: 409, Summary: "The request conflicts with the current state."},
	{Code: "validation_failed", Status: 422, Summary: "The request body or parameters were rejected."},
	{Code: "rate_limited", Status: 429, Summary: "Too many requests, retry after the Retry-After delay."},
	{Code: "step_up_required", Status: 403, Summary: "This action needs a fresh step-up proof from the user."},
	{Code: "step_up_code_required", Status: 403, Summary: "This action needs a one-time step-up code."},
}

type codeFact struct {
	Code    string `json:"code"`
	Status  int    `json:"status,omitempty"`
	Summary string `json:"summary"`
}

// httpStatusByName maps a Go constant name such as StatusNotFound to its number.
func httpStatusByName() map[string]int {
	m := map[string]int{}
	for c := 100; c < 600; c++ {
		t := http.StatusText(c)
		if t == "" {
			continue
		}
		n := strings.NewReplacer(" ", "", "-", "", "'", "").Replace(t)
		m["Status"+n] = c
	}
	return m
}

// loadStatuses reads mk(http.StatusX, errCodeY, ...) calls so the fixture carries the
// HTTP status where the classifier states one.
func loadStatuses() (map[string]int, error) {
	f, err := parse(apiSrc)
	if err != nil {
		return nil, err
	}
	consts := constStrings(f, "errCode")
	names := httpStatusByName()
	out := map[string]int{}
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}
		fn, ok := call.Fun.(*ast.Ident)
		if !ok || fn.Name != "mk" {
			return true
		}
		sel, ok := call.Args[0].(*ast.SelectorExpr)
		id, ok2 := call.Args[1].(*ast.Ident)
		if ok && ok2 {
			if code, found := consts[id.Name]; found && names[sel.Sel.Name] != 0 {
				out[code] = names[sel.Sel.Name]
			}
		}
		return true
	})
	return out, nil
}

func summaryOf(e entry) string {
	s := e.Why
	if s == "" {
		return capitalize(strings.ReplaceAll(e.Code, "_", " ")) + "."
	}
	if i := strings.Index(s, ". "); i > 0 {
		s = s[:i+1]
	}
	return s
}

func facts(out []entry) ([]codeFact, error) {
	status, err := loadStatuses()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var fs []codeFact
	for _, t := range transportCodes {
		seen[t.Code] = true
		fs = append(fs, t)
	}
	for _, e := range out {
		if seen[e.Code] {
			continue
		}
		seen[e.Code] = true
		fs = append(fs, codeFact{Code: e.Code, Status: status[e.Code], Summary: summaryOf(e)})
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].Code < fs[j].Code })
	return fs, nil
}

func render() (map[string][]byte, error) {
	var all []entry
	for _, load := range []func() ([]entry, error){loadFailure, loadIAC, loadAPI} {
		es, err := load()
		if err != nil {
			return nil, err
		}
		all = append(all, es...)
	}
	// First source wins on a shared code, failure text is the deploy facing one.
	seen := map[string]bool{}
	var out []entry
	for _, e := range all {
		if !seen[e.Code] {
			seen[e.Code] = true
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	var b bytes.Buffer
	b.WriteString("// Code generated by scripts/gen-errorcodes; DO NOT EDIT.\n\npackage main\n\n")
	b.WriteString("// registeredErrorCodes is every stable server error code, sorted. Why and Fix are empty\n")
	b.WriteString("// where the registry holds only the code, error_codes_text.go fills those.\n")
	b.WriteString("var registeredErrorCodes = []errorCodeInfo{\n")
	for _, e := range out {
		fmt.Fprintf(&b, "\t{Code: %q, Source: %q, Why: %q, Fix: %q},\n", e.Code, e.Source, e.Why, e.Fix)
	}
	b.WriteString("}\n")
	cli, err := format.Source(b.Bytes())
	if err != nil {
		return nil, err
	}
	fs, err := facts(out)
	if err != nil {
		return nil, err
	}
	fixture, err := json.MarshalIndent(fs, "", "  ")
	if err != nil {
		return nil, err
	}
	goSDK, err := format.Source(renderGo(fs))
	if err != nil {
		return nil, err
	}
	return map[string][]byte{
		outRel:     cli,
		fixtureRel: append(fixture, '\n'),
		goSDKRel:   goSDK,
		tsSDKRel:   renderTS(fs),
		pySDKRel:   renderPy(fs),
	}, nil
}

func camel(code string) string {
	var b strings.Builder
	for _, p := range strings.Split(code, "_") {
		b.WriteString(capitalize(p))
	}
	return b.String()
}

func renderGo(fs []codeFact) []byte {
	var b bytes.Buffer
	b.WriteString(`// Code generated by scripts/gen-errorcodes; DO NOT EDIT.

package levelrail

import "errors"

// ErrorCode is a stable machine-readable error code from the control plane.
type ErrorCode string

const (
`)
	for _, f := range fs {
		fmt.Fprintf(&b, "\t// ErrorCode%s: %s\n\tErrorCode%s ErrorCode = %q\n", camel(f.Code), f.Summary, camel(f.Code), f.Code)
	}
	b.WriteString(`)

// IsCode reports whether err wraps an *APIError carrying code.
func IsCode(err error, code ErrorCode) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Code == string(code)
}
`)
	return b.Bytes()
}

func renderTS(fs []codeFact) []byte {
	var b bytes.Buffer
	b.WriteString("// Code generated by scripts/gen-errorcodes; DO NOT EDIT.\n\nimport { LevelrailApiError } from \"./errors.ts\";\n\n")
	b.WriteString("/** Stable machine-readable error codes from the control plane. */\nexport const ErrorCode = {\n")
	for _, f := range fs {
		fmt.Fprintf(&b, "  %s: %q,\n", f.Code, f.Code)
	}
	b.WriteString("} as const;\n\nexport type KnownErrorCode = (typeof ErrorCode)[keyof typeof ErrorCode];\n\n")
	b.WriteString("/** True when err is an API error carrying code. */\nexport function isErrorCode(err: unknown, code: KnownErrorCode): err is LevelrailApiError {\n  return err instanceof LevelrailApiError && err.code === code;\n}\n")
	return b.Bytes()
}

func renderPy(fs []codeFact) []byte {
	var b bytes.Buffer
	b.WriteString("# Code generated by scripts/gen-errorcodes; DO NOT EDIT.\n\"\"\"Stable machine-readable error codes from the control plane.\"\"\"\nfrom typing import Tuple\n\nfrom .client import APIError\n\n")
	for _, f := range fs {
		fmt.Fprintf(&b, "%s = %q\n", strings.ToUpper(f.Code), f.Code)
	}
	b.WriteString("\nALL_CODES: Tuple[str, ...] = (\n")
	for _, f := range fs {
		fmt.Fprintf(&b, "    %s,\n", strings.ToUpper(f.Code))
	}
	b.WriteString(")\n\n\ndef is_code(err: BaseException, code: str) -> bool:\n    \"\"\"True when err is an APIError carrying code.\"\"\"\n    return isinstance(err, APIError) and err.code == code\n")
	return b.Bytes()
}

func parse(path string) (*ast.File, error) {
	return parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
}

func unquote(e ast.Expr) (string, bool) {
	bl, ok := e.(*ast.BasicLit)
	if !ok || bl.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(bl.Value)
	return s, err == nil
}

func constStrings(f *ast.File, prefix string) map[string]string {
	m := map[string]string{}
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, sp := range gd.Specs {
			vs := sp.(*ast.ValueSpec)
			for i, n := range vs.Names {
				if i < len(vs.Values) && strings.HasPrefix(n.Name, prefix) {
					if s, ok := unquote(vs.Values[i]); ok {
						m[n.Name] = s
					}
				}
			}
		}
	}
	return m
}

func loadIAC() ([]entry, error) {
	f, err := parse(iacSrc)
	if err != nil {
		return nil, err
	}
	var out []entry
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, sp := range gd.Specs {
			vs := sp.(*ast.ValueSpec)
			if len(vs.Names) != 1 || len(vs.Values) != 1 || !strings.HasPrefix(vs.Names[0].Name, "Code") {
				continue
			}
			code, ok := unquote(vs.Values[0])
			if !ok {
				continue
			}
			doc := vs.Doc.Text()
			if doc == "" && len(gd.Specs) == 1 {
				doc = gd.Doc.Text()
			}
			name := vs.Names[0].Name
			i := strings.Index(doc, name+" means ")
			if i < 0 {
				return nil, fmt.Errorf("%s: %s needs a doc comment starting %q", iacSrc, name, name+" means ")
			}
			why := strings.TrimSpace(strings.ReplaceAll(doc[i+len(name)+len(" means "):], "\n", " "))
			out = append(out, entry{Code: code, Source: "plan and apply", Why: capitalize(why)})
		}
	}
	return out, nil
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func loadFailure() ([]entry, error) {
	f, err := parse(failureSrc)
	if err != nil {
		return nil, err
	}
	consts := constStrings(f, "Code")
	var out []entry
	ast.Inspect(f, func(n ast.Node) bool {
		cl, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		var e entry
		for _, el := range cl.Elts {
			kv, ok := el.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			key, ok := kv.Key.(*ast.Ident)
			if !ok {
				continue
			}
			switch key.Name {
			case "code":
				if id, ok := kv.Value.(*ast.Ident); ok {
					e.Code = consts[id.Name]
				}
			case "cause":
				e.Why, _ = unquote(kv.Value)
			case "fix":
				e.Fix, _ = unquote(kv.Value)
			}
		}
		if e.Code != "" && e.Why != "" {
			e.Source = "deploy"
			out = append(out, e)
		}
		return true
	})
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: no failure classes found", failureSrc)
	}
	return out, nil
}

func loadAPI() ([]entry, error) {
	f, err := parse(apiSrc)
	if err != nil {
		return nil, err
	}
	var out []entry
	for _, v := range constStrings(f, "errCode") {
		out = append(out, entry{Code: v, Source: "api"})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: no error codes found", apiSrc)
	}
	return out, nil
}
