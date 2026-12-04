package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func newTraceSwitchFixture(t *testing.T) (envFixture, *telemetry.DB) {
	t.Helper()
	f := newEnvFixture(t)
	f.rt.logger = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	tel, err := telemetry.Open(t.Context(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Close() })
	WithTraceStore(tel)(f.rt)
	if err := f.db.UpdateIngressSettings(t.Context(), store.IngressSettings{PrimaryDomain: "panel.example.com"}); err != nil {
		t.Fatal(err)
	}
	return f, tel
}

func decodeSwitch(t *testing.T, body []byte) traceSwitchResource {
	t.Helper()
	var out traceSwitchResource
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return out
}

const traceSwitchPath = "/api/v1/apps/web/tracing/switch"

func TestTraceSwitch_OnReportsSpansAndOffRemovesOnlyItsOwn(t *testing.T) {
	f, tel := newTraceSwitchFixture(t)
	f.do(t, f.cookie, http.MethodPut, "/api/v1/apps/web/env", `{"set":{"OTEL_SERVICE_NAME":"mine"}}`, http.StatusOK)

	preview := decodeSwitch(t, f.do(t, f.cookie, http.MethodGet, traceSwitchPath+"?runtime=deno", "", http.StatusOK).Body.Bytes())
	if preview.Enabled || preview.Instrumentation != traceSwitchAutomatic || len(preview.Blockers) != 0 {
		t.Fatalf("preview = %+v", preview)
	}
	for _, v := range preview.Vars {
		want := traceVarWillAdd
		if v.Name == otelServiceKey {
			want = traceVarUserSet
		}
		if v.State != want {
			t.Fatalf("%s state = %s, want %s", v.Name, v.State, want)
		}
	}

	on := f.do(t, f.cookie, http.MethodPost, traceSwitchPath, `{"runtime":"deno"}`, http.StatusAccepted)
	if strings.Contains(on.Body.String(), "Bearer d") {
		t.Fatalf("response leaks the key: %s", on.Body)
	}
	got := decodeSwitch(t, on.Body.Bytes())
	if !got.Enabled || got.Redeploy == nil || got.Redeploy.State != "started" || got.Spans == nil || got.Spans.Arrived {
		t.Fatalf("on = %+v", got)
	}
	svc, err := f.db.GetDesiredService(t.Context(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if svc.Env[otelServiceKey] != "mine" || svc.Env[otelDenoKey] != "true" || svc.Env[otelEndpointKey] == "" {
		t.Fatalf("env = %v", svc.Env)
	}
	if _, plain := svc.Env[otelHeadersKey]; plain || !slices.Contains(store.SecretEnvNames(svc.SecretEnv), otelHeadersKey) {
		t.Fatalf("header must be a secret only: env=%v secret=%v", svc.Env, svc.SecretEnv)
	}

	now := time.Now()
	if err := tel.WriteSpans(t.Context(), []telemetry.Span{{ResourceID: "service:web", TraceID: "0a", SpanID: "01", Name: "GET /", StartNs: now.UnixNano(), EndNs: now.UnixNano() + 1000}}); err != nil {
		t.Fatal(err)
	}
	status := decodeSwitch(t, f.do(t, f.cookie, http.MethodGet, traceSwitchPath, "", http.StatusOK).Body.Bytes())
	if status.Spans == nil || !status.Spans.Arrived {
		t.Fatalf("spans = %+v", status.Spans)
	}

	// A value the user edits after the switch wrote it stays.
	f.do(t, f.cookie, http.MethodPut, "/api/v1/apps/web/env", `{"set":{"OTEL_EXPORTER_OTLP_PROTOCOL":"http/json"}}`, http.StatusOK)
	off := f.serve(authedRequest(t, f.cookie, http.MethodDelete, traceSwitchPath, ""))
	if off.Code != http.StatusAccepted && off.Code != http.StatusConflict {
		t.Fatalf("off = %d %s", off.Code, off.Body)
	}
	if off.Code == http.StatusConflict {
		// The first redeploy may still be recorded as running in this fixture.
		finishRunningAttempts(t, f.db, "web")
		off = f.do(t, f.cookie, http.MethodDelete, traceSwitchPath, "", http.StatusAccepted)
	}
	res := decodeSwitch(t, off.Body.Bytes())
	if res.Enabled || !slices.Contains(res.Kept, otelProtocolKey) || !slices.Contains(res.Removed, otelHeadersKey) {
		t.Fatalf("off = %+v", res)
	}
	svc, err = f.db.GetDesiredService(t.Context(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if svc.Env[otelServiceKey] != "mine" || svc.Env[otelProtocolKey] != "http/json" || svc.Env[otelEndpointKey] != "" || slices.Contains(store.SecretEnvNames(svc.SecretEnv), otelHeadersKey) {
		t.Fatalf("env after off = %v %v", svc.Env, svc.SecretEnv)
	}
	if ok, _ := f.rt.secrets.Exists(t.Context(), traceIngestSecretsKey("web"), traceIngestKeyName); ok {
		t.Fatal("the key the switch created must be removed")
	}
}

func TestTraceSwitch_RefusesUserExporterAndMissingDeploy(t *testing.T) {
	f, _ := newTraceSwitchFixture(t)
	tok := restoreGateToken(t, f, "sens", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive})
	if rec := f.serve(bearerRequest(http.MethodPost, traceSwitchPath, `{}`, tok)); rec.Code != http.StatusForbidden {
		t.Fatalf("without deploy = %d %s", rec.Code, rec.Body)
	}
	f.do(t, f.cookie, http.MethodPut, "/api/v1/apps/web/env", `{"set":{"OTEL_EXPORTER_OTLP_ENDPOINT":"https://elsewhere.example"}}`, http.StatusOK)
	rec := f.do(t, f.cookie, http.MethodPost, traceSwitchPath, `{}`, http.StatusConflict)
	if !strings.Contains(rec.Body.String(), errCodeTraceSwitchBlocked) {
		t.Fatalf("body = %s", rec.Body)
	}
	svc, err := f.db.GetDesiredService(t.Context(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(store.SecretEnvNames(svc.SecretEnv), otelHeadersKey) {
		t.Fatalf("blocked switch wrote secrets: %v", svc.SecretEnv)
	}
}

func TestTraceSwitch_PerAppDeployDenyHolds(t *testing.T) {
	f, _ := newTraceSwitchFixture(t)
	tok := restoreGateToken(t, f, "denied", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive, AbilityDeploy})
	if err := f.db.SavePolicy(t.Context(), store.Policy{ID: "pol_nodeploy", Name: "nodeploy", Document: `{"Statement":[{"Effect":"Deny","Action":["deploy"],"Resource":["app:web"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.AttachPolicy(t.Context(), "att_nodeploy", "pol_nodeploy", store.PrincipalTypeToken, "denied"); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		if rec := f.serve(bearerRequest(method, traceSwitchPath, `{}`, tok)); rec.Code != http.StatusForbidden {
			t.Fatalf("%s with deploy denied = %d %s", method, rec.Code, rec.Body)
		}
	}
	svc, err := f.db.GetDesiredService(t.Context(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if svc.Env[otelEndpointKey] != "" {
		t.Fatalf("denied caller changed env: %v", svc.Env)
	}
}

func TestTraceSwitch_EndpointAndRollbackRules(t *testing.T) {
	f, _ := newTraceSwitchFixture(t)
	req := authedRequest(t, f.cookie, http.MethodGet, traceSwitchPath, "")
	req.Host = "attacker.example"
	if got := decodeSwitch(t, f.serve(req).Body.Bytes()); got.Endpoint != "https://panel.example.com/api/v1/otlp" {
		t.Fatalf("default endpoint = %q", got.Endpoint)
	}
	for endpoint, want := range map[string]bool{"http://collector.example.com": true, "http://10.0.0.4:4318": false, "http://collector": false, "https://collector.example.com": false} {
		if publicHTTPEndpoint(endpoint) != want {
			t.Errorf("publicHTTPEndpoint(%q) != %v", endpoint, want)
		}
	}
	wrote := envApplyRequest{Set: map[string]string{"A": "1", "B": "1"}, SecretSet: map[string]string{otelHeadersKey: "ours"}}
	before := store.DesiredService{Env: map[string]string{}}
	cur := store.DesiredService{Env: map[string]string{"A": "1", "B": "edited"}}
	undo := onlyUntouched(undoEnvRequest(before, wrote, ""), wrote, cur, "theirs")
	if !slices.Equal(undo.Unset, []string{"A"}) || len(undo.SecretDelete) != 0 {
		t.Fatalf("undo = %+v", undo)
	}
}

func TestRuntimeOfImage(t *testing.T) {
	for image, want := range map[string]string{
		"denoland/deno:2.4": "deno", "node:22-alpine": "node", "registry.example:5000/library/python@sha256:ab": "python",
		"mcr.microsoft.com/dotnet/aspnet:9.0": "dotnet", "ghcr.io/me/app:v1": "",
	} {
		if got := runtimeOfImage(image); got != want {
			t.Errorf("runtimeOfImage(%q) = %q, want %q", image, got, want)
		}
	}
}

func finishRunningAttempts(t *testing.T, db *store.DB, app string) {
	t.Helper()
	list, err := db.ListDeployAttempts(t.Context(), app)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range list {
		if a.Status == store.DeployAttemptStatusRunning {
			if err := db.FinishDeployAttempt(t.Context(), a.ID, store.DeployAttemptStatusSucceeded, time.Now(), ""); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestTraceSwitch_ProtectedEnvironmentNeedsConfirmAndApproval(t *testing.T) {
	f, _ := newTraceSwitchFixture(t)
	ctx := t.Context()
	if err := f.db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "p", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SaveEnvironment(ctx, store.Environment{ID: "env_prod", ProjectID: "proj_1", Name: "production", Protected: true, CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetServiceEnvironment(ctx, "web", "env_prod"); err != nil {
		t.Fatal(err)
	}
	rec := f.serve(authedRequest(t, f.cookie, http.MethodPost, traceSwitchPath, `{}`))
	if rec.Code < http.StatusBadRequest {
		t.Fatalf("without confirm = %d %s", rec.Code, rec.Body)
	}
	svc, err := f.db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if svc.Env[otelEndpointKey] != "" {
		t.Fatalf("refused switch wrote env: %v", svc.Env)
	}
	got := decodeSwitch(t, f.do(t, f.cookie, http.MethodPost, traceSwitchPath, `{"confirm":true}`, http.StatusAccepted).Body.Bytes())
	if got.Redeploy == nil || got.Redeploy.State != "pending_approval" || got.Redeploy.ApprovalID == "" {
		t.Fatalf("redeploy = %+v", got.Redeploy)
	}
}
