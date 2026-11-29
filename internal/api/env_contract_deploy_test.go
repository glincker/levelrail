package api

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"strings"
	"testing"
)

func TestEnvContractDeploy_ImageDeployBlockAndWarn(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, inspectResolver{})
	requireEnvKey(t, db, "NEED_ME")
	deploy := func(image string) (int, string, string) {
		rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"`+image+`"}`))
		return rec.Code, rec.Body.String(), rec.Header().Get(envContractWarningHeader)
	}

	setEnvContractMode(rt, db, "block")
	code, body, _ := deploy("nginx:2")
	if code != http.StatusConflict {
		t.Fatalf("block deploy = %d %s", code, body)
	}
	assertBlocked(t, bytes.NewBufferString(body), "NEED_ME")
	svc, _ := db.GetDesiredService(t.Context(), "web")
	if svc.Image != "nginx:1" {
		t.Fatalf("blocked deploy changed image to %s", svc.Image)
	}

	setEnvContractMode(rt, db, "warn")
	code, body, header := deploy("nginx:2")
	if code != http.StatusAccepted || header != "NEED_ME" {
		t.Fatalf("warn deploy = %d header %q %s", code, header, body)
	}
}

func TestEnvContractDeploy_BuildTriggerBlocks(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, inspectResolver{})
	requireEnvKey(t, db, "NEED_ME")
	setEnvContractMode(rt, db, "block")
	rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/builds", `{"repo_url":"https://example.com/r.git","ref":"main"}`))
	if rec.Code == http.StatusNotImplemented {
		t.Skip("no builder configured in this fixture")
	}
	if rec.Code != http.StatusConflict {
		t.Fatalf("block build = %d %s", rec.Code, rec.Body.String())
	}
}

func TestEnvContractPut_RejectsPerAppMode(t *testing.T) {
	f := newEnvFixture(t)
	body := `{"mode":"block","rules":[{"key":"NEED_ME","required":true}]}`
	rec := f.do(t, f.cookie, http.MethodPut, "/api/v1/apps/web/env/contract", body, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "env.contract.mode") {
		t.Fatalf("body = %s", rec.Body.String())
	}
	f.do(t, f.cookie, http.MethodPut, "/api/v1/apps/web/env/contract", `{"mode":"warn","rules":[{"key":"NEED_ME","required":true}]}`, http.StatusOK)
}

// deployEntryGuards lists the operator deploy entries that must run the pre-deploy contract gate.
var deployEntryGuards = map[string]string{
	"deploys.go": "applyDeploy",
	"builds.go":  "handleTriggerBuild",
}

func TestEnvContractDeploy_EntriesCallTheGate(t *testing.T) {
	fset := token.NewFileSet()
	for file, fn := range deployEntryGuards {
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Name.Name != fn {
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if c, ok := n.(*ast.CallExpr); ok {
					if s, ok := c.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "envContractDeployGuard" {
						found = true
					}
				}
				return true
			})
		}
		if !found {
			t.Errorf("%s:%s does not call envContractDeployGuard", file, fn)
		}
	}
}
