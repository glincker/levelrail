package main

import (
	"strings"
	"testing"
)

func loginRoutes() map[string]string {
	const failed = `"registry_pull_denied":true,"status":"failed","phase":"succeeded","outcome":"failed","source":"image"`
	routes := map[string]string{
		"GET /api/v1/apps/auth/deploys/latest":   `{"id":"d1","service_name":"auth","image":"r/auth:2",` + failed + `,"failure":{"code":"registry_auth_failed"}}`,
		"GET /api/v1/apps/tag/deploys/latest":    `{"id":"d2","service_name":"tag","image":"r/tag:9",` + failed + `,"failure":{"code":"image_pull_failed"}}`,
		"GET /api/v1/apps/ok/deploys/latest":     `{"id":"d3","service_name":"ok","image":"r/ok:1","status":"succeeded","outcome":"healthy"}`,
		"GET /api/v1/apps/gated/deploys/latest":  `{"id":"d4","service_name":"gated","image":"r/gated:2",` + failed + `,"failure":{"code":"registry_auth_failed"}}`,
		"GET /api/v1/apps/built/deploys/latest":  `{"id":"d5","service_name":"built","image":"r/built:2","status":"failed","outcome":"failed","source":"webhook","registry_pull_denied":true,"failure":{"code":"registry_auth_failed"}}`,
		"GET /api/v1/apps/logged/deploys/latest": `{"id":"d6","service_name":"logged","image":"r/logged:1","status":"failed","phase":"succeeded","outcome":"failed","source":"image","failure":{"code":"registry_auth_failed"}}`,
		"GET /api/v1/apps/auth":                  `{"name":"auth","image":"r/auth:2"}`,
		"GET /api/v1/apps/gated":                 `{"name":"gated","image":"r/gated:2"}`,
		"POST /api/v1/apps/auth/deploys":         `{"deploy_id":"n1"}`,
		"POST /api/v1/apps/gated/deploys":        `{"pending_approval":{"id":"ap1"}}`,
	}
	const path, saved = "/api/v1/registry-credentials/c1", `{"id":"c1","name":"ghcr"}`
	routes["PUT "+path] = saved
	routes["GET "+path] = saved
	routes["POST "+path+"/test"] = `{}`
	routes["GET "+path+"/usage"] = `{"services":["auth","tag","ok","gated","built","logged"]}`
	return routes
}

func posts(seen []string) string {
	var out []string
	for _, s := range seen {
		if strings.HasPrefix(s, "POST /api/v1/apps/") || strings.HasPrefix(s, "PUT ") {
			out = append(out, s)
		}
	}
	return strings.Join(out, ",")
}

var loginUpdateArgs = []string{"registry-credentials", "update", "c1", "--name", "ghcr", "--registry-host", "ghcr.io", "--username", "u", "--password", "s3cret", "--expires-at", ""}

func TestRegistryCredentialUpdate_NamesAffectedApps(t *testing.T) {
	var seen []string
	url := actionServer(t, loginRoutes(), &seen)
	code, out, errOut := runCLI(append(loginUpdateArgs, "--api-url", url, "--token", "t")...)
	if code != exitOK || !strings.Contains(errOut, "2 to redeploy") || !strings.Contains(errOut, "--redeploy-failed") ||
		!strings.Contains(errOut, "builds retry d5") || !strings.Contains(errOut, "apps diagnose logged") || strings.Contains(errOut, "  ok") {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
	if posts(seen) != "PUT /api/v1/registry-credentials/c1" || strings.Contains(out+errOut, "s3cret") {
		t.Fatalf("writes %q out %q err %q", posts(seen), out, errOut)
	}
}

func TestRegistryCredentialUpdate_RedeployFailed(t *testing.T) {
	var seen []string
	url := actionServer(t, loginRoutes(), &seen)
	args := append(loginUpdateArgs, "--redeploy-failed", "--api-url", url, "--token", "t")

	code, _, errOut := runCLI(append(args, "--dry-run")...)
	if code != exitOK || posts(seen) != "" || !strings.Contains(errOut, "r/auth:2") {
		t.Fatalf("dry run: code %d writes %q err %q", code, posts(seen), errOut)
	}
	code, _, errOut = runCLI(args...)
	if code == exitOK || !strings.Contains(errOut, "--yes") || strings.Contains(posts(seen), "POST") {
		t.Fatalf("unconfirmed: code %d writes %q err %q", code, posts(seen), errOut)
	}
	seen = nil
	code, out, errOut := runCLI(append(args, "--yes", "--json")...)
	want := "PUT /api/v1/registry-credentials/c1,POST /api/v1/apps/auth/deploys,POST /api/v1/apps/gated/deploys"
	if code != exitOK || posts(seen) != want || !strings.Contains(out, actionPending) || strings.Contains(out+errOut, "s3cret") {
		t.Fatalf("redeploy: code %d writes %q out %q err %q", code, posts(seen), out, errOut)
	}

	routes := loginRoutes()
	delete(routes, "POST /api/v1/apps/auth/deploys")
	seen = nil
	url = actionServer(t, routes, &seen)
	code, out, errOut = runCLI(append(loginUpdateArgs, "--redeploy-failed", "--yes", "--api-url", url, "--token", "t")...)
	if code == exitOK || !strings.Contains(posts(seen), "apps/gated/deploys") || !strings.Contains(errOut, "auth: failed") {
		t.Fatalf("one refusal must not hide the rest: code %d writes %q out %q err %q", code, posts(seen), out, errOut)
	}

	delete(routes, "POST /api/v1/registry-credentials/c1/test")
	seen = nil
	code, _, errOut = runCLI(append(loginUpdateArgs, "--redeploy-failed", "--yes", "--api-url", url, "--token", "t")...)
	if code == exitOK || strings.Contains(posts(seen), "apps/") || !strings.Contains(errOut, "login test failed") {
		t.Fatalf("failed login test: code %d writes %q err %q", code, posts(seen), errOut)
	}
}
