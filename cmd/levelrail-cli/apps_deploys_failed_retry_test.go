package main

import (
	"strings"
	"testing"
	"time"
)

func outageAttempt(id, app, image, source, status, phase, code string, retryable bool) string {
	r, cause := "false", ""
	if retryable {
		r = "true"
	}
	if retryable || code == "disk_full" {
		cause = code
	}
	return `{"id":"` + id + `","service_name":"` + app + `","image":"` + image + `","source":"` + source + `","status":"` + status +
		`","phase":"` + phase + `","outcome":"failed","branch":"main","started_at":"` + time.Now().UTC().Format(time.RFC3339) +
		`","commit_sha":"abc123","control_plane_cause":"` + cause + `","failure":{"code":"` + code + `","retryable":` + r + `}}`
}

func outageRoutes() map[string]string {
	build := outageAttempt("b1", "api", "r/api:abc", "webhook", "failed", "", "git_host_unreachable", true)
	img := outageAttempt("i1", "web", "r/web:2", "image", "failed", "succeeded", "registry_rate_limited", true)
	bad := outageAttempt("c1", "cc", "r/cc:2", "webhook", "failed", "", "compile_error", false)
	locked := outageAttempt("p1", "vault", "r/v:2", "image", "failed", "succeeded", "registry_rate_limited", true)
	disk := outageAttempt("f1", "big", "r/big:2", "image", "failed", "succeeded", "disk_full", false)
	stale := outageAttempt("o1", "moved", "r/m:2", "image", "failed", "succeeded", "registry_rate_limited", true)
	return map[string]string{
		"GET /api/v1/deploys/failed": "[" + strings.Join([]string{build, img, bad, locked, disk, stale}, ",") + "]",
		"GET /api/v1/environments":   `[{"id":"e1","protected":true}]`,
		// down is a rollout failure the failed list does not carry.
		"GET /api/v1/apps":                      `[{"name":"down","status":{"variant":"destructive"}},{"name":"fine","status":{"variant":"success"}}]`,
		"GET /api/v1/apps/down/deploys/latest":  outageAttempt("r1", "down", "r/down:2", "image", "failed", "succeeded", "docker_unreachable", true),
		"GET /api/v1/apps/api/deploys/latest":   build,
		"GET /api/v1/apps/web/deploys/latest":   img,
		"GET /api/v1/apps/cc/deploys/latest":    bad,
		"GET /api/v1/apps/vault/deploys/latest": locked,
		"GET /api/v1/apps/big/deploys/latest":   disk,
		"GET /api/v1/apps/moved/deploys/latest": outageAttempt("o2", "moved", "r/m:3", "image", "succeeded", "", "registry_rate_limited", true),
		"GET /api/v1/apps/api":                  `{"name":"api","image":"r/api:old"}`,
		"GET /api/v1/apps/web":                  `{"name":"web","image":"r/web:1","pending_image":"r/web:2"}`,
		"GET /api/v1/apps/vault":                `{"name":"vault","image":"r/v:1","environment_id":"e1"}`,
		"GET /api/v1/apps/big":                  `{"name":"big","image":"r/big:2"}`,
		"GET /api/v1/apps/down":                 `{"name":"down","image":"r/down:2"}`,
		"GET /api/v1/apps/api/protection":       `{"protected":false}`,
		"GET /api/v1/apps/web/protection":       `{"protected":false}`,
		"GET /api/v1/apps/big/protection":       `{"protected":false}`,
		"GET /api/v1/apps/down/protection":      `{"protected":false}`,
		"GET /api/v1/resilience/disk":           `{"worst":"critical","refusing":true,"volumes":[{"name":"data","free_bytes":1,"total_bytes":100,"level":"critical"}]}`,
	}
}

func runRetry(t *testing.T, routes map[string]string, extra ...string) (int, string, string, []string) {
	t.Helper()
	var seen []string
	url := actionServer(t, routes, &seen)
	args := append([]string{"apps", "deploys", "failed", "--retry", "--poll-interval", "1ms", "--api-url", url, "--token", "t"}, extra...)
	code, out, errOut := runCLI(args...)
	var writes []string
	for _, s := range seen {
		if !strings.HasPrefix(s, "GET ") {
			writes = append(writes, s)
		}
	}
	return code, out, errOut, writes
}

func TestAppsDeploysFailedRetry_PlanAndRefusals(t *testing.T) {
	code, out, errOut, writes := runRetry(t, outageRoutes(), "--dry-run")
	if code != exitOK || len(writes) != 0 {
		t.Fatalf("code %d writes %v err %q", code, writes, errOut)
	}
	for _, want := range []string{"3 deploy(s) to retry", "cause git_host_unreachable", "branch main", "image now:    r/web:2", "cause docker_unreachable",
		"cc: skipped: not an outage cause: compile_error", "vault: skipped: the app is in a protected environment",
		"big: skipped: not an outage cause: disk_full", "moved: skipped: a newer deploy exists"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("plan missing %q:\n%s%s", want, errOut, out)
		}
	}
	code, _, errOut, writes = runRetry(t, outageRoutes())
	if code == exitOK || len(writes) != 0 || !strings.Contains(errOut, "--yes") {
		t.Fatalf("unconfirmed: code %d writes %v err %q", code, writes, errOut)
	}
	_, _, errOut, _ = runRetry(t, outageRoutes(), "--code", "disk_full", "--dry-run")
	if !strings.Contains(errOut, "still short") || !strings.Contains(errOut, "1 deploy(s) to retry") {
		t.Fatalf("disk: %q", errOut)
	}
}

func TestAppsDeploysFailedRetry_RunsAndReportsThisDeploy(t *testing.T) {
	routes := outageRoutes()
	routes["POST /api/v1/apps/web/deploys"] = `{"deploy_id":"n1"}`
	routes["GET /api/v1/apps/web/deploys/n1"] = `{"id":"n1","outcome":"healthy"}`
	routes["POST /api/v1/apps/down/deploys"] = `{"deploy_id":"n2"}`
	routes["GET /api/v1/apps/down/deploys/n2"] = `{"id":"n2","outcome":"failed","failure":{"code":"docker_unreachable"}}`
	code, out, errOut, writes := runRetry(t, routes, "--yes", "--code", "registry_rate_limited")
	if code != exitOK || strings.Join(writes, ",") != "POST /api/v1/apps/web/deploys" || !strings.Contains(out, "web: done: deploy n1 is healthy") {
		t.Fatalf("code %d writes %v out %q err %q", code, writes, out, errOut)
	}
	code, out, _, _ = runRetry(t, routes, "--yes", "--code", "docker_unreachable")
	if code == exitOK || !strings.Contains(out, "down: failed: deploy n2 failed: docker_unreachable") {
		t.Fatalf("still broken: code %d out %q", code, out)
	}
}

func TestAppsDeploysFailedRetry_StopsWhileOutageLasts(t *testing.T) {
	routes := map[string]string{"GET /api/v1/environments": `[]`, "GET /api/v1/apps": `[]`}
	var list []string
	for _, app := range []string{"a", "b", "c"} {
		at := outageAttempt("d-"+app, app, "r/"+app+":1", "image", "failed", "succeeded", "registry_rate_limited", true)
		list = append(list, at)
		routes["GET /api/v1/apps/"+app+"/deploys/latest"] = at
		routes["GET /api/v1/apps/"+app] = `{"name":"` + app + `","image":"r/` + app + `:1"}`
		routes["GET /api/v1/apps/"+app+"/protection"] = `{}`
		routes["POST /api/v1/apps/"+app+"/deploys"] = `{"deploy_id":"n-` + app + `"}`
		routes["GET /api/v1/apps/"+app+"/deploys/n-"+app] = `{"id":"n","outcome":"failed","control_plane_cause":"registry_rate_limited","failure":{"code":"registry_rate_limited"}}`
	}
	routes["GET /api/v1/deploys/failed"] = "[" + strings.Join(list, ",") + "]"
	code, out, errOut, writes := runRetry(t, routes, "--yes")
	if code == exitOK || len(writes) != 2 || !strings.Contains(out, "c: skipped: not tried") {
		t.Fatalf("code %d writes %v out %q err %q", code, writes, out, errOut)
	}
}

// An app can log "429 too many requests"; only the control plane's text may call it an outage.
func TestAppsDeploysFailedRetry_LogTextIsNotAnOutage(t *testing.T) {
	app429 := strings.Replace(outageAttempt("x1", "noisy", "r/n:1", "webhook", "failed", "", "registry_rate_limited", true),
		`"control_plane_cause":"registry_rate_limited"`, `"control_plane_cause":""`, 1)
	upload := outageAttempt("u1", "up", "r/u:1", "upload", "failed", "", "docker_unreachable", true)
	routes := map[string]string{
		"GET /api/v1/environments": `[]`, "GET /api/v1/apps": `[]`,
		"GET /api/v1/deploys/failed":            "[" + app429 + "," + upload + "]",
		"GET /api/v1/apps/noisy/deploys/latest": app429,
		"GET /api/v1/apps/up/deploys/latest":    upload,
		"GET /api/v1/apps/up":                   `{"name":"up","image":"r/u:0"}`,
		"GET /api/v1/apps/up/protection":        `{}`,
	}
	code, _, errOut, writes := runRetry(t, routes, "--yes")
	if code != exitOK || len(writes) != 0 || !strings.Contains(errOut, "only the log suggests registry_rate_limited") ||
		!strings.Contains(errOut, "a upload build cannot be repeated") {
		t.Fatalf("code %d writes %v err %q", code, writes, errOut)
	}
}

// A refused rebuild call proves no outage unless the attempt it recorded does.
func TestAppsDeploysFailedRetry_CallErrorDoesNotStopTheRest(t *testing.T) {
	routes := map[string]string{"GET /api/v1/environments": `[]`, "GET /api/v1/apps": `[]`}
	var list []string
	for _, app := range []string{"a", "b", "c"} {
		at := outageAttempt("d-"+app, app, "r/"+app+":1", "webhook", "failed", "", "git_host_unreachable", true)
		list = append(list, at)
		routes["GET /api/v1/apps/"+app+"/deploys/latest"] = at
		routes["GET /api/v1/apps/"+app] = `{"name":"` + app + `","image":"r/` + app + `:0"}`
		routes["GET /api/v1/apps/"+app+"/protection"] = `{}`
	}
	routes["GET /api/v1/deploys/failed"] = "[" + strings.Join(list, ",") + "]"
	code, out, errOut, writes := runRetry(t, routes, "--yes")
	if code == exitOK || len(writes) != 3 || strings.Contains(out, "not tried") || !strings.Contains(errOut, "failed commit: abc123") {
		t.Fatalf("code %d writes %v out %q err %q", code, writes, out, errOut)
	}
}
