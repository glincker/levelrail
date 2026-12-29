package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// unwiredHandlers may only shrink: a name leaves once its route is registered.
var unwiredHandlers = []string{}

// unreferencedHandlers names the Router handle* methods that nothing outside their own body mentions.
func unreferencedHandlers(t *testing.T, sources map[string]string) []string {
	t.Helper()
	fset := token.NewFileSet()
	declared := map[string]bool{}
	used := map[string]bool{}
	for name, src := range sources {
		file, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, decl := range file.Decls {
			own := ""
			if fn, ok := decl.(*ast.FuncDecl); ok && isRouterMethod(fn) && strings.HasPrefix(fn.Name.Name, "handle") {
				own = fn.Name.Name
				declared[own] = true
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name != own {
					used[sel.Sel.Name] = true
				}
				return true
			})
		}
	}
	var out []string
	for name := range declared {
		if !used[name] {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func isRouterMethod(fn *ast.FuncDecl) bool {
	if fn.Recv == nil || len(fn.Recv.List) != 1 {
		return false
	}
	star, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	id, ok := star.X.(*ast.Ident)
	return ok && id.Name == "Router"
}

func TestUnreferencedHandlersAreFound(t *testing.T) {
	t.Parallel()
	const decls = "package api\nfunc (rt *Router) handleWired() {}\nfunc (rt *Router) handleLost() { rt.handleLost() }\n"
	got := unreferencedHandlers(t, map[string]string{
		"a.go": decls,
		"b.go": "package api\n// rt.handleLost\nfunc (rt *Router) routes() { _ = rt.handleWired }\n",
	})
	if !slices.Equal(got, []string{"handleLost"}) {
		t.Fatalf("unreferenced = %v, want [handleLost]", got)
	}
}

func TestEveryHandlerIsReferenced(t *testing.T) {
	t.Parallel()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string]string{}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(filepath.Clean(name))
		if err != nil {
			t.Fatal(err)
		}
		sources[name] = string(src)
	}
	got := unreferencedHandlers(t, sources)
	for _, name := range got {
		if !slices.Contains(unwiredHandlers, name) {
			t.Errorf("%s has no caller: register its route", name)
		}
	}
	for _, name := range unwiredHandlers {
		if !slices.Contains(got, name) {
			t.Errorf("%s is wired or gone: remove it from unwiredHandlers", name)
		}
	}
}
