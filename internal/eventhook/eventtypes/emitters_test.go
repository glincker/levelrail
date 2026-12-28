package eventtypes

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Audit types are named from the request path, so no literal for them exists.
var (
	auditResources = []string{"apps", "databases", "users", "tokens", "settings"}
	auditVerbs     = []string{"create", "update", "delete", "deploy", "rollback"}
)

// emitterSources collects the string literals and eventtypes selectors of the
// server code. The CLI is left out: its command names look like event types.
func emitterSources(t *testing.T) (literals, constants map[string]bool) {
	t.Helper()
	literals, constants = map[string]bool{}, map[string]bool{}
	fset := token.NewFileSet()
	for _, root := range []string{"../..", "../../../cmd/levelrail"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "eventtypes" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.BasicLit:
					if v, err := strconv.Unquote(x.Value); x.Kind == token.STRING && err == nil {
						literals[v] = true
					}
				case *ast.SelectorExpr:
					if pkg, ok := x.X.(*ast.Ident); ok && pkg.Name == "eventtypes" {
						constants[x.Sel.Name] = true
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatalf("read source under %s: %v", root, err)
		}
	}
	return literals, constants
}

// constantNames maps each event type declared as a constant here to its name.
func constantNames(t *testing.T) map[string]string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "eventtypes.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for i, name := range spec.Names {
			if i >= len(spec.Values) {
				break
			}
			if lit, ok := spec.Values[i].(*ast.BasicLit); ok {
				if v, err := strconv.Unquote(lit.Value); err == nil {
					names[v] = name.Name
				}
			}
		}
		return true
	})
	return names
}

func TestEveryListedEventTypeHasAnEmitter(t *testing.T) {
	literals, constants := emitterSources(t)
	names := constantNames(t)
	for _, typ := range All() {
		resource, verb, _ := strings.Cut(typ, ".")
		if slices.Contains(auditResources, resource) && slices.Contains(auditVerbs, verb) {
			continue
		}
		if name, ok := names[typ]; ok && constants[name] {
			continue
		}
		if !literals[typ] {
			t.Errorf("%q is listed but nothing emits it", typ)
		}
	}
}
