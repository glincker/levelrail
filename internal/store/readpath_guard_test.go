package store

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// hotReadPaths are read on most requests and must not wait behind the single writer connection.
var hotReadPaths = map[string][]string{
	"deploy_attempt.go":        {"ListDeployAttempts"},
	"deploy_attempt_page.go":   {"queryLightAttempts"},
	"deploy_attempt_latest.go": {"LatestDeployActivity"},
	"nodes.go":                 {"ListNodes", "ListNodeStatusEventsBefore"},
	"user.go":                  {"ListUsers"},
	"tokens.go":                {"GetAPITokenByHash"},
}

func TestHotReadPathsUseReader(t *testing.T) {
	for file, funcs := range hotReadPaths {
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		bodies := map[string]*ast.BlockStmt{}
		for _, d := range parsed.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok {
				bodies[fn.Name.Name] = fn.Body
			}
		}
		for _, name := range funcs {
			body, ok := bodies[name]
			if !ok {
				t.Errorf("%s: %s is gone, update the list", file, name)
				continue
			}
			reads, writer := 0, 0
			ast.Inspect(body, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok || (sel.Sel.Name != "QueryContext" && sel.Sel.Name != "QueryRowContext") {
					return true
				}
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == "db" {
					writer++
				} else {
					reads++
				}
				return true
			})
			if writer > 0 || reads == 0 {
				t.Errorf("%s: %s must query through db.reader()", file, name)
			}
		}
	}
}

// A revoke committed on the writer is seen by the very next lookup on the read pool.
func TestTokenLookupSeesRevokeAtOnce(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveAPIToken(ctx, APIToken{ID: "tok", Name: "tok", TokenHash: "h", Abilities: []string{"read"}}); err != nil {
		t.Fatal(err)
	}
	if got, err := db.GetAPITokenByHash(ctx, "h"); err != nil || got.RevokedAt != nil {
		t.Fatalf("before revoke: %+v, %v", got, err)
	}
	if err := db.RevokeAPIToken(ctx, "tok"); err != nil {
		t.Fatal(err)
	}
	if got, err := db.GetAPITokenByHash(ctx, "h"); err == nil && got.RevokedAt == nil {
		t.Fatal("revoked token still looks live")
	}
}
