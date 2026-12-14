package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// extractDispatchedVerbs returns every verb the CLI dispatches on, read from the non-test sources in dir.
func extractDispatchedVerbs(dir string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	found := map[string]bool{}
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			return nil, err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if fd, ok := n.(*ast.FuncDecl); ok && fd.Name.Name == "isCloudAWSService" {
				ast.Inspect(fd, func(m ast.Node) bool {
					if sw, ok := m.(*ast.SwitchStmt); ok {
						collectCaseStrings(sw, found)
					}
					return true
				})
			}
			// hubProviders dispatches `hub <provider>` through a map, not a switch.
			if vs, ok := n.(*ast.ValueSpec); ok && len(vs.Names) == 1 && (vs.Names[0].Name == "cloudPowerVerbs" || vs.Names[0].Name == "hubProviders") && len(vs.Values) == 1 {
				if cl, ok := vs.Values[0].(*ast.CompositeLit); ok {
					collectAPICmdKeys(cl, found, true)
				}
			}
			if cl, ok := n.(*ast.CompositeLit); ok {
				collectAPICmdKeys(cl, found, false)
			}
			sw, ok := n.(*ast.SwitchStmt)
			if !ok {
				return true
			}
			if sw.Tag == nil {
				collectVerbEqCases(sw, found)
				return true
			}
			if isArgsZero(sw.Tag) {
				collectCaseStrings(sw, found)
			}
			return true
		})
	}
	out := make([]string, 0, len(found))
	for v := range found {
		out = append(out, v)
	}
	sort.Strings(out)
	return out, nil
}

// collectVerbEqCases counts `case verb == "x"` clauses of a tagless switch, the nested cloud instances dispatch.
func collectVerbEqCases(sw *ast.SwitchStmt, found map[string]bool) {
	for _, stmt := range sw.Body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		for _, expr := range cc.List {
			be, ok := expr.(*ast.BinaryExpr)
			if !ok || be.Op != token.EQL {
				continue
			}
			if id, ok := be.X.(*ast.Ident); !ok || id.Name != "verb" {
				continue
			}
			if lit, ok := be.Y.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if v, err := strconv.Unquote(lit.Value); err == nil {
					found[v] = true
				}
			}
		}
	}
}

func isArgsZero(expr ast.Expr) bool {
	if id, ok := expr.(*ast.Ident); ok && id.Name == "sub" {
		return true
	}
	idx, ok := expr.(*ast.IndexExpr)
	if !ok {
		return false
	}
	ident, ok := idx.X.(*ast.Ident)
	if !ok || ident.Name != "args" {
		return false
	}
	lit, ok := idx.Index.(*ast.BasicLit)
	return ok && lit.Value == "0"
}

func collectCaseStrings(sw *ast.SwitchStmt, found map[string]bool) {
	for _, stmt := range sw.Body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		for _, expr := range cc.List {
			lit, ok := expr.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				continue
			}
			v, err := strconv.Unquote(lit.Value)
			if err != nil {
				continue
			}
			if v == "-h" || v == "--help" || v == "help" {
				continue
			}
			found[v] = true
		}
	}
}

// collectAPICmdKeys counts the keys of a map[string]apiCmd or map[string]pathVerb literal as dispatched verbs, since dispatchSub tables have no switch.
func collectAPICmdKeys(cl *ast.CompositeLit, found map[string]bool, anyValue bool) {
	mt, ok := cl.Type.(*ast.MapType)
	if !ok {
		return
	}
	if !anyValue {
		if v, ok := mt.Value.(*ast.Ident); !ok || v.Name != "apiCmd" && v.Name != "pathVerb" {
			return
		}
	}
	for _, el := range cl.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		if lit, ok := kv.Key.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if v, err := strconv.Unquote(lit.Value); err == nil {
				found[v] = true
			}
		}
	}
}
