package api

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const stackV1 = `
services:
  db:
    image: postgres:16-alpine
    volumes: ["data:/var/lib/postgresql/data"]
  api:
    image: nginx:1.27
    depends_on:
      db: {condition: service_healthy}
  web:
    image: nginx:1.27
    ports: ["80"]
    depends_on: [api]
  debug:
    image: busybox
    profiles: [debug]
`

const stackV2 = `
services:
  db:
    image: postgres:16-alpine
    volumes: ["data:/var/lib/postgresql/data"]
  api:
    image: nginx:1.28
  web:
    image: nginx:1.28
    ports: ["80"]
`

func composeDo(t *testing.T, rt *Router, cookie *http.Cookie, method, path, body string, want int) []byte {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
	if rec.Code != want {
		t.Fatalf("%s %s status = %d, want %d; body = %s", method, path, rec.Code, want, rec.Body.String())
	}
	return rec.Body.Bytes()
}

func TestComposeStack_DeployStatusRollbackDown(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	var dep composeDeployResponse
	_ = json.Unmarshal(composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack/compose", stackV1, http.StatusOK), &dep)
	if dep.Revision != 1 || len(dep.Services) != 3 || strings.Join(dep.Skipped, ",") != "debug" {
		t.Fatalf("deploy v1 = revision %d, %d services, skipped %v", dep.Revision, len(dep.Services), dep.Skipped)
	}
	api, err := db.GetDesiredService(ctx, "stack-api")
	if err != nil || strings.Join(api.DependsOnHealthy, ",") != "db" {
		t.Fatalf("stack-api DependsOnHealthy = %v, %v", api, err)
	}

	if err := db.UpsertConditions(ctx, applicationControllerName("stack-db"), []reconcile.Condition{{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue, Reason: "Running", LastTransitionTime: time.Now()}}); err != nil {
		t.Fatalf("UpsertConditions() error = %v", err)
	}
	if err := db.UpsertConditions(ctx, applicationControllerName("stack-api"), []reconcile.Condition{{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: "CreateFailed", Message: "pull denied", LastTransitionTime: time.Now()}}); err != nil {
		t.Fatalf("UpsertConditions() error = %v", err)
	}
	var stack composeStackResource
	_ = json.Unmarshal(composeDo(t, rt, cookie, http.MethodGet, "/api/v1/apps/stack/compose", "", http.StatusOK), &stack)
	if stack.Phase != composePhaseDegraded || stack.Revision != 1 || len(stack.Services) != 3 {
		t.Fatalf("stack = %+v, want degraded at revision 1 with 3 services", stack)
	}
	if s := stack.Services[0]; s.Key != "api" || s.Reason != "CreateFailed" || s.Message != "pull denied" {
		t.Errorf("api service view = %+v", s)
	}

	_ = json.Unmarshal(composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack/compose?profiles=debug", stackV2, http.StatusOK), &dep)
	if dep.Revision != 2 {
		t.Fatalf("deploy v2 revision = %d, want 2", dep.Revision)
	}
	if web, _ := db.GetDesiredService(ctx, "stack-web"); web == nil || web.Image != "nginx:1.28" {
		t.Fatalf("after v2, stack-web = %+v", web)
	}

	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack/compose/rollback", "", http.StatusOK)
	if web, _ := db.GetDesiredService(ctx, "stack-web"); web == nil || web.Image != "nginx:1.27" {
		t.Fatalf("after rollback, stack-web = %+v, want nginx:1.27", web)
	}
	var revs struct {
		Revisions []composeRevisionResource `json:"revisions"`
	}
	_ = json.Unmarshal(composeDo(t, rt, cookie, http.MethodGet, "/api/v1/apps/stack/compose/revisions", "", http.StatusOK), &revs)
	if len(revs.Revisions) != 3 || revs.Revisions[0].Source != store.ComposeRevisionSourceRollback {
		t.Fatalf("revisions = %+v, want 3 with a rollback on top", revs.Revisions)
	}
	var one composeRevisionResource
	_ = json.Unmarshal(composeDo(t, rt, cookie, http.MethodGet, "/api/v1/apps/stack/compose/revisions/2", "", http.StatusOK), &one)
	if !strings.Contains(one.Compose, "nginx:1.28") || strings.Join(one.Profiles, ",") != "debug" {
		t.Errorf("revision 2 = %+v", one)
	}

	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack/compose/redeploy", `{"service":"web"}`, http.StatusAccepted)
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack/compose/redeploy", `{"service":"nope"}`, http.StatusNotFound)

	var list struct {
		Stacks []composeStackListItem `json:"stacks"`
	}
	_ = json.Unmarshal(composeDo(t, rt, cookie, http.MethodGet, "/api/v1/compose", "", http.StatusOK), &list)
	if len(list.Stacks) != 1 || list.Stacks[0].AppID != "stack" || list.Stacks[0].Revision != 3 {
		t.Fatalf("stacks = %+v", list.Stacks)
	}

	var down map[string]any
	_ = json.Unmarshal(composeDo(t, rt, cookie, http.MethodDelete, "/api/v1/apps/stack/compose", "", http.StatusOK), &down)
	if kept, _ := down["volumes_kept"].([]any); len(kept) != 1 {
		t.Errorf("down volumes_kept = %v, want the db volume", down["volumes_kept"])
	}
	if svcs, _ := db.ListServicesByApp(ctx, "stack"); len(svcs) != 0 {
		t.Errorf("after down, %d services remain", len(svcs))
	}
	composeDo(t, rt, cookie, http.MethodGet, "/api/v1/apps/stack/compose", "", http.StatusNotFound)
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack/compose/rollback", "", http.StatusNotFound)
}

// Clients tell a plain app from a stack by this answer: itself as the only service, no revision.
func TestGetComposeStack_PlainApp(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps", `{"name":"plain","image":"nginx:1.27","port":80}`, http.StatusCreated)
	var got map[string]any
	_ = json.Unmarshal(composeDo(t, rt, cookie, http.MethodGet, "/api/v1/apps/plain/compose", "", http.StatusOK), &got)
	services, _ := got["services"].([]any)
	if _, has := got["revision"]; has || got["app_id"] != "plain" || len(services) != 1 {
		t.Fatalf("plain app answer = %v", got)
	}
	if svc, _ := services[0].(map[string]any); svc["name"] != "plain" {
		t.Errorf("service = %v, want the app itself", svc)
	}

	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/solo/compose", "services:\n  web:\n    image: nginx:1.27\n", http.StatusOK)
	composeDo(t, rt, cookie, http.MethodGet, "/api/v1/apps/solo-web/compose", "", http.StatusNotFound)
	var stack composeStackResource
	_ = json.Unmarshal(composeDo(t, rt, cookie, http.MethodGet, "/api/v1/apps/solo/compose", "", http.StatusOK), &stack)
	if stack.Revision != 1 || len(stack.Services) != 1 || stack.Services[0].Name != "solo-web" {
		t.Errorf("one service stack = %+v", stack)
	}
}

func TestComposeStack_RollbackWithoutEarlierRevision(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/solo/compose", stackV2, http.StatusOK)
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/solo/compose/rollback", "", http.StatusConflict)
}

// TestComposeStack_RollbackRestoresVariables checks a file with a required variable rolls back with its own
// value, which is stored sealed, never returned, and gone once the stack is.
func TestComposeStack_RollbackRestoresVariables(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	vault := secrets.NewManager(db, mk)
	rt.secrets, rt.composeSecrets = vault, vault
	deployWith := func(value string) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{
			"compose_yaml": "services:\n  api:\n    image: levelrail/api:2\n    environment:\n      API_LOGIN: \"${LOGIN_VALUE:?set it}\"\n",
			"variables":    map[string]string{"LOGIN_VALUE": value},
		})
		req := authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/vars/compose", string(body))
		req.Header.Set("Content-Type", "application/json")
		if rec := serve(rt, req); rec.Code != http.StatusOK {
			t.Fatalf("deploy = %d %s", rec.Code, rec.Body.String())
		}
	}
	deployWith("first-value")
	deployWith("second-value")
	for _, target := range []struct {
		body, want string
	}{{`{"revision":1}`, "first-value"}, {`{"revision":2}`, "second-value"}, {`{"revision":3}`, "first-value"}} {
		composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/vars/compose/rollback", target.body, http.StatusOK)
		svc, err := db.GetDesiredService(ctx, "vars-api")
		if err != nil || svc.Env["API_LOGIN"] != target.want {
			t.Fatalf("rollback %s: service = %+v, %v; want %s", target.body, svc, err, target.want)
		}
	}
	ns := composeVariablesNamespace("vars")
	sealed, err := db.GetSecretValue(ctx, ns, composeVariablesKey(1))
	if err != nil || len(sealed) == 0 || strings.Contains(string(sealed), "first-value") {
		t.Fatalf("stored variables are missing or plain: %v", err)
	}
	for _, path := range []string{"revisions", "revisions/1"} {
		if got := composeDo(t, rt, cookie, http.MethodGet, "/api/v1/apps/vars/compose/"+path, "", http.StatusOK); strings.Contains(string(got), "first-value") {
			t.Errorf("%s returns a variable value", path)
		}
	}
	if teardownErr, err := rt.deleteApp(ctx, "vars-api"); err != nil || teardownErr != nil {
		t.Fatalf("delete = %v, %v", teardownErr, err)
	}
	if vars, err := rt.loadComposeVariables(ctx, "vars", 1); err != nil || vars != nil {
		t.Errorf("after the stack is gone %d variables remain, %v", len(vars), err)
	}
}

func TestComposeRollbackKeepsInheritedVariables(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	vault := secrets.NewManager(db, mk)
	rt.secrets, rt.composeSecrets = vault, vault
	deploy := func(image string, variables map[string]string) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{
			"compose_yaml": "services:\n  api:\n    image: " + image + "\n    environment:\n      LOGIN: \"${LOGIN:-none}\"\n",
			"variables":    variables,
		})
		req := authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/inherit/compose", string(body))
		req.Header.Set("Content-Type", "application/json")
		if rec := serve(rt, req); rec.Code != http.StatusOK {
			t.Fatalf("deploy = %d %s", rec.Code, rec.Body.String())
		}
	}
	deploy("nginx:1", map[string]string{"LOGIN": "first-value"})
	deploy("nginx:2", nil)
	deploy("nginx:3", map[string]string{"LOGIN": "second-value"})
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/inherit/compose/rollback", `{"revision":2}`, http.StatusOK)
	svc, err := db.GetDesiredService(context.Background(), "inherit-api")
	if err != nil || svc.Env["LOGIN"] != "first-value" {
		t.Fatalf("service = %+v, %v; want first-value", svc, err)
	}
}

func TestComposeStackPhase(t *testing.T) {
	t.Parallel()
	svc := func(ready string, suspended bool) composeServiceStatus {
		return composeServiceStatus{Ready: ready, Suspended: suspended}
	}
	tr, fa, un := string(reconcile.ConditionTrue), string(reconcile.ConditionFalse), string(reconcile.ConditionUnknown)
	tests := []struct {
		name     string
		services []composeServiceStatus
		want     string
	}{
		{"empty", nil, composePhaseStopped},
		{"all ready", []composeServiceStatus{svc(tr, false), svc(tr, false)}, composePhaseRunning},
		{"one waiting", []composeServiceStatus{svc(tr, false), svc(un, false)}, composePhaseProgressing},
		{"one failed", []composeServiceStatus{svc(tr, false), svc(fa, false), svc(un, false)}, composePhaseDegraded},
		{"all failed", []composeServiceStatus{svc(fa, false), svc(fa, false)}, composePhaseFailed},
		{"all suspended", []composeServiceStatus{svc(un, true), svc(un, true)}, composePhaseStopped},
		{"ready plus suspended", []composeServiceStatus{svc(tr, false), svc(un, true)}, composePhaseRunning},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := composeStackPhase(tt.services); got != tt.want {
				t.Errorf("composeStackPhase() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPreviewCompose(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		body      string
		profiles  []string
		wantValid bool
		check     func(t *testing.T, got composePreviewResponse)
	}{
		{
			name: "detects services, volumes, env kinds", wantValid: true,
			body: "services:\n  app:\n    image: ghost:5\n    ports: [\"2368\"]\n    volumes: [\"content:/var/lib/ghost/content\"]\n    environment:\n      DB_PASSWORD: ${SERVICE_PASSWORD_DB}\n      API_KEY: plain-secret\n      SMTP_HOST: ${SERVICE_SMTP_HOST}\n      URL: ${SERVICE_FQDN_APP}\n    healthcheck: {test: [\"CMD\", \"wget\", \"-q\", \"http://localhost:2368\"]}\n",
			check: func(t *testing.T, got composePreviewResponse) {
				svc := got.Services[0]
				if svc.Port != 2368 || len(svc.Volumes) != 1 || svc.Healthcheck == "" {
					t.Errorf("service = %+v", svc)
				}
				env := map[string]composePreviewEnv{}
				for _, e := range svc.Env {
					env[e.Key] = e
				}
				if !env["DB_PASSWORD"].Generated || env["API_KEY"].Value != "" || !env["API_KEY"].Secret || !env["SMTP_HOST"].Required || !env["URL"].Required {
					t.Errorf("env = %+v", env)
				}
			},
		},
		{
			name: "lists every validation error", wantValid: false,
			body: "services:\n  a: {image: x, privileged: true}\n  b: {image: y, network_mode: host}\n",
			check: func(t *testing.T, got composePreviewResponse) {
				if len(got.Errors) != 2 {
					t.Errorf("errors = %v, want 2", got.Errors)
				}
			},
		},
		{
			name: "profiles skip and list", wantValid: true, profiles: nil,
			body: "services:\n  a: {image: x}\n  b: {image: y, profiles: [extra]}\n",
			check: func(t *testing.T, got composePreviewResponse) {
				if len(got.Services) != 1 || strings.Join(got.Skipped, ",") != "b" || strings.Join(got.Profiles, ",") != "extra" {
					t.Errorf("got = %+v", got)
				}
			},
		},
		{
			name: "bind mount needs root", wantValid: true,
			body: "services:\n  a:\n    image: x\n    volumes: [\"/srv/data:/data\"]\n",
			check: func(t *testing.T, got composePreviewResponse) {
				if !got.NeedsRoot {
					t.Error("NeedsRoot = false, want true")
				}
			},
		},
		{name: "not yaml", body: "services: [", wantValid: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := previewCompose([]byte(tt.body), tt.profiles, false)
			if got.Valid != tt.wantValid {
				t.Fatalf("Valid = %v, want %v; errors = %v", got.Valid, tt.wantValid, got.Errors)
			}
			if tt.check != nil {
				tt.check(t, got)
			}
		})
	}
}

func TestComposeServiceControlsUnknownService(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack/compose", stackV1, http.StatusOK)
	for _, path := range []string{"restart", "stop", "start"} {
		composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack/compose/services/nope/"+path, "", http.StatusNotFound)
	}
	composeDo(t, rt, cookie, http.MethodGet, "/api/v1/apps/stack/compose/services/nope/logs", "", http.StatusNotFound)
}

func TestTemplateUpgradeRollback_NeedsSameStackAndVariables(t *testing.T) {
	rt, db := newTestRouter(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	vault := secrets.NewManager(db, mk)
	rt.secrets, rt.composeSecrets = vault, vault
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	deploy := func(image string) store.ComposeRevision {
		t.Helper()
		body, _ := json.Marshal(map[string]any{
			"compose_yaml": "services:\n  api:\n    image: " + image + "\n    environment:\n      API_LOGIN: \"${LOGIN_VALUE:?set it}\"\n",
			"variables":    map[string]string{"LOGIN_VALUE": "saved-value"},
		})
		req := authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/upg/compose", string(body))
		req.Header.Set("Content-Type", "application/json")
		if rec := serve(rt, req); rec.Code != http.StatusOK {
			t.Fatalf("deploy = %d %s", rec.Code, rec.Body.String())
		}
		rev, err := db.GetComposeRevision(ctx, "upg", 0)
		if err != nil {
			t.Fatal(err)
		}
		return rev
	}
	from, to := deploy("levelrail/api:1"), deploy("levelrail/api:2")
	try := func(from store.ComposeRevision, upgraded, wantStatus int, wantImage string) {
		t.Helper()
		st := templateUpgradeState{latest: from}
		st.plan.AppID = "upg"
		w := &captureWriter{header: http.Header{}}
		r := authedRequest(t, cookie, http.MethodPost, "/", "")
		_, _, ok := rt.rollbackTemplateUpgrade(w, r.WithContext(withSystemDeploy(r.Context())), st, upgraded)
		if ok != (wantStatus == 0) || w.status != wantStatus || strings.Contains(w.body.String(), "saved-value") {
			t.Errorf("rollback ok = %v, status %d %s; want status %d", ok, w.status, w.body.String(), wantStatus)
		}
		svc, err := db.GetDesiredService(ctx, "upg-api")
		if err != nil || svc.Image != wantImage || svc.Env["API_LOGIN"] != "saved-value" {
			t.Errorf("service image = %v, %v; want %s with the saved variable", svc, err, wantImage)
		}
	}
	replaced := from
	replaced.CreatedAt = from.CreatedAt.Add(-time.Hour)
	try(replaced, to.Revision, http.StatusConflict, "levelrail/api:2")
	try(from, to.Revision-1, http.StatusConflict, "levelrail/api:2")
	if err := db.SaveSecretValue(ctx, composeVariablesNamespace("upg"), composeVariablesKey(from.Revision), []byte("damaged")); err != nil {
		t.Fatal(err)
	}
	try(from, to.Revision, http.StatusInternalServerError, "levelrail/api:2")
	deploy("levelrail/api:3")
	try(to, to.Revision+1, 0, "levelrail/api:2")
}

func TestComposeRedeployRefusedMemberRestartsNothing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		set  func(ctx context.Context, db *store.DB) error
		want int
	}{
		{"locked", func(ctx context.Context, db *store.DB) error {
			return db.SetAppProtection(ctx, "stack-web", "demo week", "admin")
		}, http.StatusLocked},
		{"offline", func(ctx context.Context, db *store.DB) error {
			return moveToOfflineNode(ctx, db, "stack-web")
		}, http.StatusConflict},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rt, db := newTestRouter(t)
			cookie := loginTestSession(t, rt, db)
			ctx := context.Background()
			composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack/compose", stackV1, http.StatusOK)
			if err := tc.set(ctx, db); err != nil {
				t.Fatal(err)
			}
			nonces := func() map[string]string {
				out := map[string]string{}
				for _, n := range []string{"stack-api", "stack-db", "stack-web"} {
					out[n] = guardedNonce(t, db, n)
				}
				return out
			}
			before := nonces()
			composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack/compose/redeploy", `{}`, tc.want)
			if after := nonces(); !maps.Equal(before, after) {
				t.Errorf("a refused redeploy restarted members: %v to %v", before, after)
			}
			// A redeploy of another member is not held back by this one.
			composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack/compose/redeploy", `{"service":"api"}`, http.StatusAccepted)
		})
	}
}

func TestComposeRedeploy_CreateFailedLandsOnARestartAttempt(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack/compose", stackV1, http.StatusOK)
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack/compose/redeploy", `{"service":"web"}`, http.StatusAccepted)

	web, err := db.GetDesiredService(ctx, "stack-web")
	if err != nil {
		t.Fatalf("GetDesiredService() error = %v", err)
	}
	if err := db.RecordRolloutFailure(ctx, web.Name, web.Image, "CreateFailed"); err != nil {
		t.Fatalf("RecordRolloutFailure() error = %v", err)
	}
	latest, err := rt.latestDeployAttempt(ctx, web.Name)
	if err != nil || latest == nil {
		t.Fatalf("latestDeployAttempt() = %v, %v", latest, err)
	}
	if latest.Source != store.DeployAttemptSourceRestart || latest.Status != store.DeployAttemptStatusFailed {
		t.Errorf("newest attempt = source %q status %q, want a failed restart", latest.Source, latest.Status)
	}
}
