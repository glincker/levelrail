package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const repairTestSecret = "hunter2hunter2"

func seedRepairFailure(t *testing.T, db *store.DB) {
	t.Helper()
	ctx := context.Background()
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	svc.Env = map[string]string{"DB_PASSWORD": repairTestSecret}
	if err := db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Minute)
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "dep_bad", ServiceName: "web", Image: "levelrail/web:2", Source: store.DeployAttemptSourceImage,
		Status: store.DeployAttemptStatusRunning, StartedAt: at,
	}); err != nil {
		t.Fatal(err)
	}
	msg := "login with " + repairTestSecret + " failed, set the following environment:\n-e FEATURE_MODE=on"
	if err := db.FinishDeployAttempt(ctx, "dep_bad", store.DeployAttemptStatusFailed, at.Add(time.Second), msg); err != nil {
		t.Fatal(err)
	}
}

func repairCallT(t *testing.T, rt *Router, req *http.Request, want int) fixit.RepairSession {
	t.Helper()
	rec := serve(rt, req)
	if rec.Code != want {
		t.Fatalf("%s %s = %d, want %d: %s", req.Method, req.URL.Path, rec.Code, want, rec.Body.String())
	}
	var s fixit.RepairSession
	if want < 300 {
		if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func repairProposalOf(t *testing.T, s fixit.RepairSession, kind string) string {
	t.Helper()
	for _, p := range s.Proposals {
		if p.Kind == kind {
			return `{"proposal":` + strconv.Itoa(p.N) + `,"rev":` + strconv.Itoa(s.Rev) + `}`
		}
	}
	t.Fatalf("no %s proposal in %+v", kind, s.Proposals)
	return ""
}

func repairEnvOf(t *testing.T, db *store.DB) map[string]string {
	t.Helper()
	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	return svc.Env
}

func TestRepairApproveVerifiesBeforeReportingFixed(t *testing.T) {
	t.Parallel()
	rt, db, cookie := newProtectedGateRouter(t, false)
	seedRepairFailure(t, db)
	ctx := context.Background()
	set := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/settings/runtime/"+runtimesettings.KeyRepairSettleSeconds, `{"value":"0"}`))
	if set.Code != http.StatusOK {
		t.Fatalf("set settle = %d %s", set.Code, set.Body.String())
	}
	base := "/api/v1/apps/web/repairs"
	s := repairCallT(t, rt, authedRequest(t, cookie, http.MethodPost, base, `{}`), http.StatusCreated)
	row, err := db.GetRepairSession(ctx, "web", s.ID)
	if err != nil || strings.Contains(string(row.Data), repairTestSecret) {
		t.Fatalf("stored session leaks the secret or is missing: %v %s", err, row.Data)
	}

	deployOnly := seedMatrixToken(t, db, "repair-deploy", []string{AbilityRead, AbilityDeploy})
	approve := base + "/" + s.ID + "/approve"
	repairCallT(t, rt, bearerRequest(http.MethodPost, approve, repairProposalOf(t, s, fixit.ProposalEnv), deployOnly), http.StatusForbidden)
	if got := repairCallT(t, rt, authedRequest(t, cookie, http.MethodGet, base+"/"+s.ID, ""), http.StatusOK); len(got.Attempts) != 0 || got.Status != fixit.RepairOpen {
		t.Fatalf("a refused change must cost nothing: %+v", got)
	}
	if repairEnvOf(t, db)["FEATURE_MODE"] != "" {
		t.Fatal("env changed without write ability")
	}

	// The refused attempt moved the session on, so the old revision no longer approves.
	repairCallT(t, rt, authedRequest(t, cookie, http.MethodPost, approve, repairProposalOf(t, s, fixit.ProposalEnv)), http.StatusConflict)
	s = repairCallT(t, rt, authedRequest(t, cookie, http.MethodGet, base+"/"+s.ID, ""), http.StatusOK)
	got := repairCallT(t, rt, authedRequest(t, cookie, http.MethodPost, approve, repairProposalOf(t, s, fixit.ProposalEnv)), http.StatusAccepted)
	if got.Status != fixit.RepairVerifying || got.Last().DeployID == "" || repairEnvOf(t, db)["FEATURE_MODE"] != "on" {
		t.Fatalf("after approve: %+v", got)
	}
	if got = repairCallT(t, rt, authedRequest(t, cookie, http.MethodGet, base+"/"+s.ID, ""), http.StatusOK); got.Status != fixit.RepairVerifying {
		t.Fatalf("fixed without proof of health: %+v", got)
	}
	if err := db.SetDeployAttemptRollout(ctx, got.Last().DeployID, store.RolloutStateServing); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertConditions(ctx, applicationControllerName("web"), []reconcile.Condition{
		{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue, Reason: "Deployed", LastTransitionTime: time.Now()},
	}); err != nil {
		t.Fatal(err)
	}
	if got = repairCallT(t, rt, authedRequest(t, cookie, http.MethodGet, base+"/"+s.ID, ""), http.StatusOK); got.Status != fixit.RepairFixed {
		t.Fatalf("status = %s %s", got.Status, got.Detail)
	}
}

func TestRepairStopsAtCapWhenStillFailing(t *testing.T) {
	t.Parallel()
	rt, db, cookie := newProtectedGateRouter(t, false)
	seedRepairFailure(t, db)
	ctx := context.Background()
	set := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/settings/runtime/"+runtimesettings.KeyRepairMaxAttempts, `{"value":"1"}`))
	if set.Code != http.StatusOK {
		t.Fatalf("set cap = %d %s", set.Code, set.Body.String())
	}
	base := "/api/v1/apps/web/repairs"
	s := repairCallT(t, rt, authedRequest(t, cookie, http.MethodPost, base, `{}`), http.StatusCreated)
	approve := base + "/" + s.ID + "/approve"
	got := repairCallT(t, rt, authedRequest(t, cookie, http.MethodPost, approve, repairProposalOf(t, s, fixit.ProposalRedeploy)), http.StatusAccepted)
	if err := db.UpsertConditions(ctx, applicationControllerName("web"), []reconcile.Condition{
		{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: "ReadinessFailed", Message: "no answer", LastTransitionTime: time.Now().Add(time.Second)},
	}); err != nil {
		t.Fatal(err)
	}
	deployID := got.Last().DeployID
	got = repairCallT(t, rt, authedRequest(t, cookie, http.MethodGet, base+"/"+s.ID, ""), http.StatusOK)
	if got.Status != fixit.RepairExhausted {
		t.Fatalf("status = %s %s", got.Status, got.Detail)
	}
	repairCallT(t, rt, authedRequest(t, cookie, http.MethodPost, approve, `{"proposal":1}`), http.StatusConflict)
	// The repair deploy belongs to the same chain, so opening it cannot reset the cap.
	again := repairCallT(t, rt, authedRequest(t, cookie, http.MethodPost, base, `{"deploy_id":"`+deployID+`"}`), http.StatusOK)
	if again.ID != s.ID || again.Status != fixit.RepairExhausted {
		t.Fatalf("reopen = %+v", again)
	}
}

func TestRepairApproveRefusesSupersededSession(t *testing.T) {
	t.Parallel()
	rt, db, cookie := newProtectedGateRouter(t, false)
	seedRepairFailure(t, db)
	ctx := context.Background()
	base := "/api/v1/apps/web/repairs"
	s := repairCallT(t, rt, authedRequest(t, cookie, http.MethodPost, base, `{}`), http.StatusCreated)
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "dep_good", ServiceName: "web", Image: "levelrail/web:3", Source: store.DeployAttemptSourceImage,
		Status: store.DeployAttemptStatusRunning, StartedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishDeployAttempt(ctx, "dep_good", store.DeployAttemptStatusSucceeded, time.Now(), ""); err != nil {
		t.Fatal(err)
	}
	repairCallT(t, rt, authedRequest(t, cookie, http.MethodPost, base+"/"+s.ID+"/approve", repairProposalOf(t, s, fixit.ProposalEnv)), http.StatusConflict)
	got := repairCallT(t, rt, authedRequest(t, cookie, http.MethodGet, base+"/"+s.ID, ""), http.StatusOK)
	if got.Status != fixit.RepairClosed || !strings.HasPrefix(got.Detail, "superseded") || repairEnvOf(t, db)["FEATURE_MODE"] != "" {
		t.Fatalf("stale approve: %+v", got)
	}
}

func TestRepairCapFollowsTheFailureChain(t *testing.T) {
	t.Parallel()
	rt, db, cookie := newProtectedGateRouter(t, false)
	seedRepairFailure(t, db)
	ctx := context.Background()
	set := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/settings/runtime/"+runtimesettings.KeyRepairMaxAttempts, `{"value":"1"}`))
	if set.Code != http.StatusOK {
		t.Fatalf("set cap = %d %s", set.Code, set.Body.String())
	}
	base := "/api/v1/apps/web/repairs"
	s := repairCallT(t, rt, authedRequest(t, cookie, http.MethodPost, base, `{}`), http.StatusCreated)
	got := repairCallT(t, rt, authedRequest(t, cookie, http.MethodPost, base+"/"+s.ID+"/approve", repairProposalOf(t, s, fixit.ProposalRedeploy)), http.StatusAccepted)
	finishRunningAttempts(t, db, "web")
	at := time.Now().Add(time.Second)
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "dep_bad2", ServiceName: "web", Image: "levelrail/web:3", Source: store.DeployAttemptSourceImage,
		Status: store.DeployAttemptStatusRunning, StartedAt: at,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishDeployAttempt(ctx, "dep_bad2", store.DeployAttemptStatusFailed, at, "boom"); err != nil {
		t.Fatal(err)
	}
	repairCallT(t, rt, authedRequest(t, cookie, http.MethodGet, base+"/"+got.ID, ""), http.StatusOK)
	next := repairCallT(t, rt, authedRequest(t, cookie, http.MethodPost, base, `{"deploy_id":"dep_bad2"}`), http.StatusCreated)
	if next.PriorAttempts != 1 || next.Status != fixit.RepairExhausted {
		t.Fatalf("new session reset the cap: %+v", next)
	}
}

func TestRepairInFlightApprovalIsNotOvertaken(t *testing.T) {
	t.Parallel()
	rt, db, cookie := newProtectedGateRouter(t, false)
	seedRepairFailure(t, db)
	ctx := context.Background()
	base := "/api/v1/apps/web/repairs"
	s := repairCallT(t, rt, authedRequest(t, cookie, http.MethodPost, base, `{}`), http.StatusCreated)
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Begin(1, "t", 3, time.Now().Add(-24*time.Hour)); err != nil {
		if _, err = s.Begin(len(s.Proposals), "t", 3, time.Now().Add(-24*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	repairInFlight.Store(repairKey{rt, "web"}, s.ID)
	defer repairInFlight.Delete(repairKey{rt, "web"})
	if err := rt.evaluateRepair(ctx, db, svc, &s); err != nil || s.Status != fixit.RepairApplying {
		t.Fatalf("in flight approval was timed out: %v %s", err, s.Status)
	}
	mu := repairLock(&repairApplyLocks, repairKey{rt, "web"})
	mu.Lock()
	defer mu.Unlock()
	repairCallT(t, rt, authedRequest(t, cookie, http.MethodPost, base+"/"+s.ID+"/approve", `{"proposal":1,"rev":1}`), http.StatusConflict)
}

func TestRepairRespectsProtectionAndFreeze(t *testing.T) {
	t.Parallel()
	base := "/api/v1/apps/web/repairs"

	rt, db, cookie := newProtectedGateRouter(t, true)
	rt.deploySafety = db
	seedRepairFailure(t, db)
	s := repairCallT(t, rt, authedRequest(t, cookie, http.MethodPost, base, `{}`), http.StatusCreated)
	approve := base + "/" + s.ID + "/approve"
	repairCallT(t, rt, authedRequest(t, cookie, http.MethodPost, approve, repairProposalOf(t, s, fixit.ProposalRedeploy)), http.StatusConflict)
	body := strings.TrimSuffix(repairProposalOf(t, s, fixit.ProposalRedeploy), "}") + `,"confirm":true}`
	if got := repairCallT(t, rt, authedRequest(t, cookie, http.MethodPost, approve, body), http.StatusAccepted); got.Status != fixit.RepairAwaitingApproval {
		t.Fatalf("status = %s %s", got.Status, got.Detail)
	}

	rt, db, cookie = newProtectedGateRouter(t, false)
	rt.deploySafety = db
	seedRepairFailure(t, db)
	if put := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/deploy-freeze", alwaysFrozen())); put.Code != http.StatusOK {
		t.Fatalf("freeze = %d %s", put.Code, put.Body.String())
	}
	s = repairCallT(t, rt, authedRequest(t, cookie, http.MethodPost, base, `{}`), http.StatusCreated)
	repairCallT(t, rt, authedRequest(t, cookie, http.MethodPost, base+"/"+s.ID+"/approve", repairProposalOf(t, s, fixit.ProposalEnv)), http.StatusLocked)
	if repairEnvOf(t, db)["FEATURE_MODE"] != "" {
		t.Fatal("env changed during a freeze")
	}
}

func TestRepairConfigPatchChangesOnlyItsBlock(t *testing.T) {
	t.Parallel()
	patch, err := repairAppPatch(
		[]byte(`{"image":"x","resources":{"memory_bytes":100,"nano_cpus":5},"health":{"readiness":{"path":"/a","timeout":"3s"}}}`),
		[]fixit.RepairChange{{Field: fixit.FieldMemory}, {Field: fixit.FieldHealthPath}},
		map[string]string{fixit.FieldMemory: "200", fixit.FieldHealthPath: "/b"},
	)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(patch)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"health":{"readiness":{"path":"/b","timeout":"3s"}},"resources":{"memory_bytes":200,"nano_cpus":5}}`
	if string(raw) != want {
		t.Fatalf("patch = %s", raw)
	}
}
