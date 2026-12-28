package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const agentRootUnheldFile = "testdata/agent_root_unheld.txt"

// rootWriteRoutes reads the registrations for POST, PUT and PATCH routes gated on root.
func rootWriteRoutes(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var parsed []*ast.File
	consts := map[string]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", f, err)
		}
		parsed = append(parsed, af)
		collectStringConsts(af, consts)
	}
	var out []string
	for _, af := range parsed {
		for _, d := range af.Decls {
			scope := consts
			if fd, ok := d.(*ast.FuncDecl); ok {
				scope = withLocalConsts(fd, consts)
			}
			ast.Inspect(d, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) < 2 {
					return true
				}
				if sel, ok := call.Fun.(*ast.SelectorExpr); !ok || sel.Sel.Name != "HandleFunc" {
					return true
				}
				pat, ok := evalStringExpr(call.Args[0], scope)
				method, _, found := strings.Cut(pat, " ")
				write := method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch
				if ok && found && write && strings.Contains(types.ExprString(call.Args[1]), "AbilityRoot") {
					out = append(out, pat)
				}
				return true
			})
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// A new root write is held, refused, or added to the file by hand. There is no update flag on purpose.
func TestAgentRootUnheldRatchet(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(agentRootUnheldFile)
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			known[line] = true
		}
	}
	unheld := map[string]bool{}
	for _, pat := range rootWriteRoutes(t) {
		method, _, _ := strings.Cut(pat, " ")
		if _, refused := agentRefusedRoutes[pat]; refused || isDestructiveAgentRequest(agentRequest{Method: method, Pattern: pat, Ability: AbilityRoot}) {
			continue
		}
		unheld[pat] = true
		if !known[pat] {
			t.Errorf("%s: a new unheld root route; add it to agentHostRoutes or to %s", pat, agentRootUnheldFile)
		}
	}
	for line := range known {
		if !unheld[line] {
			t.Errorf("%s: stale line, remove it from %s", line, agentRootUnheldFile)
		}
	}
}
