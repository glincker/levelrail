package api

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"path/filepath"
	"sort"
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

// deployGateCalls are the env contract gates a deploy entry may call.
var deployGateCalls = map[string]bool{
	"envContractDeployGuard": true, "envContractDeployGuardAll": true, "envContractDeployRefusal": true,
	"envContractRefusal": true, "envContractWriteGuardService": true,
}

// deployCallExempt keys are "file:Receiver.Func". Gated-by-caller entries name the gated route;
// recovery and automatic paths must stay ungated, so each carries its reason.
var deployCallExempt = map[string]string{
	"canary.go:Router.promoteCanary":                            "gated by handlePromoteCanary; the health-driven auto promote stays ungated",
	"canary.go:Router.handleStartCanary":                        "only borrows registry auth; the canary is a new clone app with no contract",
	"split_testing_http.go:Router.splitDeployImage":             "gated by handlePromoteSplit",
	"image_auto_update.go:Router.checkImageUpdate":              "automatic digest follow, not an operator change",
	"image_push_webhook.go:Router.resolvePushedDigest":          "only resolves a digest, deploys nothing",
	"release_group_approval.go:Router.resolveReleaseImage":      "only resolves a digest to pin; releaseGroupTarget.Deploy gates the contract",
	"deploy_approvers.go:Router.pinnedImage":                    "only resolves a digest, deploys nothing",
	"security_advisories_refresh.go:Router.advisoryPinnedImage": "only resolves a digest, deploys nothing",
	"docker_integration.go:Router.handleImageStatus":            "only resolves a digest, deploys nothing",
	"alert_actions.go:Router.runAppRuleAction":                  "automatic alert rule recovery redeploys the current image; recovery paths stay ungated",
	"deploys.go:Router.executeConfirmedDeploy":                  "the shared executor; every operator caller gates before it",
	"base_image_auto.go:Router.baseAutoRollback":                "recovery path stays ungated",
	"compose_updates.go:Router.composeServiceUpdate":            "reads registries only, imageTrigger is used for credentials",
}

// TestEnvContractDeploy_EveryDeployCallerIsGatedOrExempt fails when a function that deploys an
// image (executeConfirmedDeploy or imageTrigger) neither calls a contract gate nor is listed above.
func TestEnvContractDeploy_EveryDeployCallerIsGatedOrExempt(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no source files: %v", err)
	}
	fset := token.NewFileSet()
	seen := map[string]bool{}
	var missing []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			deploys, gated := false, false
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if c, ok := n.(*ast.CallExpr); ok {
					if s, ok := c.Fun.(*ast.SelectorExpr); ok {
						deploys = deploys || s.Sel.Name == "executeConfirmedDeploy" || s.Sel.Name == "imageTrigger"
						gated = gated || deployGateCalls[s.Sel.Name]
					}
				}
				return true
			})
			if !deploys {
				continue
			}
			key := f + ":" + enumReceiverName(fn) + fn.Name.Name
			seen[key] = true
			if _, exempt := deployCallExempt[key]; !gated && !exempt {
				missing = append(missing, key)
			}
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("deploy callers neither gated by the env contract nor exempt with a reason:\n%s", strings.Join(missing, "\n"))
	}
	for k := range deployCallExempt {
		if !seen[k] {
			t.Errorf("exempt entry %s no longer deploys: remove it", k)
		}
	}
}
