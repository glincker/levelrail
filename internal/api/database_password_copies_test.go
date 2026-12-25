package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/dbrotate"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

const (
	copiedPassword  = "Zk7_copied-owner-pw/19"                                     //nolint:gosec // G101: made-up credentials the redaction is tested with
	copiedAddress   = "postgres://main:Zk7_copied-owner-pw%2F19@db-main:5432/main" //nolint:gosec // G101: made-up credentials the redaction is tested with
	passwordCopyURL = "/api/v1/databases/main/password-rotation/copies"
)

// newPasswordCopyFixture has database main and one app per place a copy can hide in.
func newPasswordCopyFixture(t *testing.T) *reuseFixture {
	t.Helper()
	ctx := context.Background()
	f := newReuseFixture(t)
	f.rt.dbRotationStore = f.db
	f.rt.execRuntime = func(string) (docker.Runtime, error) { return nil, nil }
	if err := f.db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := f.mgr.SetValueGuarded(ctx, "main", database.PostgresPasswordEnvKey, copiedPassword, true); err != nil {
		t.Fatal(err)
	}
	f.app(t, "billing", map[string]string{"DATABASE_URL": copiedAddress})
	for name, env := range map[string]map[string]string{
		"cron":   {"DB_PASS": copiedPassword},
		"report": {"DSN": copiedAddress + "?schema=x"},
		// Its own login on the same host.
		"reader": {"DATABASE_URL": "postgres://reader:another-password@db-main:5432/main"}, //nolint:gosec // G101: made-up credentials the redaction is tested with
	} {
		if err := f.db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "img:v1", Port: 3000, Env: env}); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f *reuseFixture) copies(t *testing.T) (*passwordCopyScan, apiclient.DatabasePasswordCopies) {
	t.Helper()
	sc, err := f.rt.scanPasswordCopies(context.Background(), "main")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := f.rt.planPasswordCopies(context.Background(), f.adminCaller(t), sc)
	if err != nil {
		t.Fatal(err)
	}
	return sc, plan
}

// adminCaller resolves the signed-in admin the way a request does.
func (f *reuseFixture) adminCaller(t *testing.T) *refCaller {
	t.Helper()
	caller, err := f.rt.newRefCaller(authedRequest(t, f.cookie, http.MethodPost, passwordCopyURL, ""))
	if err != nil {
		t.Fatal(err)
	}
	return caller
}

func rowOf(plan apiclient.DatabasePasswordCopies, app string) *apiclient.DatabasePasswordCopy {
	for i := range plan.Copies {
		if plan.Copies[i].App == app {
			return &plan.Copies[i]
		}
	}
	return nil
}

func TestDatabasePasswordCopies_FindsEveryLayerWithoutValues(t *testing.T) {
	ctx := context.Background()
	f := newPasswordCopyFixture(t)
	if err := f.db.SetProjectEnvVars(ctx, "proj_1", map[string]string{"SHARED_DB_PASS": copiedPassword}); err != nil {
		t.Fatal(err)
	}
	_, plan := f.copies(t)
	for app, want := range map[string]apiclient.DatabasePasswordCopy{
		"cron":   {App: "cron", Key: "DB_PASS", Source: envSourceApp, Field: "password"},
		"report": {App: "report", Key: "DSN", Source: envSourceApp, Reason: copyReasonAddress},
		"web":    {App: "web", Key: "SHARED_DB_PASS", Source: envSourceProject, Field: "password"},
	} {
		if got := rowOf(plan, app); got == nil || *got != want {
			t.Errorf("%s = %+v, want %+v", app, got, want)
		}
	}
	if rowOf(plan, "reader") != nil {
		t.Error("an app with its own database login was listed")
	}

	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookie, http.MethodPost, passwordCopyURL, `{}`))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), errCodeStepUpRequired) {
		t.Fatalf("search without a password proof = %d %s", rec.Code, rec.Body.String())
	}
	body := f.post(t, passwordCopyURL, `{"step_up":{"password":"`+testAdminPassword+`"}}`, http.StatusOK, nil)
	if strings.Contains(body, "Zk7_copied") || strings.Contains(f.logs.String(), "Zk7_copied") {
		t.Error("the password is in the answer or the log")
	}
}

func TestDatabasePasswordCopies_HiddenAppBlocksWithoutDetail(t *testing.T) {
	ctx := context.Background()
	f := newPasswordCopyFixture(t)
	sc, _ := f.copies(t)
	caller := f.adminCaller(t)
	caller.policies = []store.Policy{{
		Document: `{"Statement":[{"Effect":"Deny","Action":["read","read:sensitive"],"Resource":["app:billing"]}]}`,
	}}
	plan, err := f.rt.planPasswordCopies(ctx, caller, sc)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(plan)
	if !plan.Restricted || strings.Contains(string(raw), "billing") {
		t.Fatalf("plan = %s", raw)
	}
	rec := httptest.NewRecorder()
	if !refuseRestrictedCopies(rec, plan) || rec.Code != http.StatusConflict {
		t.Fatalf("refusal = %d", rec.Code)
	}
}

func TestDatabasePasswordCopies_AgentsAreRefused(t *testing.T) {
	f := newPasswordCopyFixture(t)
	owner := storeUserWithAbilitiesForTest(t, f.db, "bot-owner@example.test", []string{AbilityRoot})
	const plain = "copies-agent-token"
	if err := f.db.SaveAPIToken(context.Background(), store.APIToken{ID: "agent", Name: "agent", TokenHash: hashToken(plain),
		Abilities: []string{AbilityRoot}, OwnerUserID: owner.ID, AgentName: "bot", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{passwordCopyURL, strings.TrimSuffix(passwordCopyURL, "/copies")} {
		if rec := gateDo(f.rt, http.MethodPost, path, plain, `{}`); rec.Code != http.StatusForbidden {
			t.Errorf("agent on %s = %d %s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestSettlePasswordCopies(t *testing.T) {
	ctx := context.Background()
	f := newPasswordCopyFixture(t)
	settle := func(choice *apiclient.DatabasePasswordCopyChoice) (bool, string) {
		rec := httptest.NewRecorder()
		_, ok := f.rt.settlePasswordCopies(rec, authedRequest(t, f.cookie, http.MethodPost, "/", ""), "main", choice)
		return ok, rec.Body.String()
	}
	linked := func(app string) int {
		svc, err := f.db.GetDesiredService(ctx, app)
		if err != nil {
			t.Fatal(err)
		}
		return len(svc.DatabaseEnv)
	}
	if ok, body := settle(nil); ok || !strings.Contains(body, passwordCopiesCodeFound) {
		t.Fatalf("without a choice = %v %s", ok, body)
	}

	_, plan := f.copies(t)
	choice := &apiclient.DatabasePasswordCopyChoice{
		PlanHash: plan.PlanHash,
		Link:     []apiclient.DatabasePasswordCopyRef{{App: "billing", Key: "DATABASE_URL"}, {App: "cron", Key: "DB_PASS"}},
		Keep:     []apiclient.DatabasePasswordCopyRef{{App: "report", Key: "DSN"}},
	}
	// Approval for one app appears after the plan was shown: nothing may be written.
	f.protect(t, "cron")
	if ok, body := settle(choice); ok || !strings.Contains(body, passwordCopiesCodeChanged) || linked("cron")+linked("billing") != 0 {
		t.Fatalf("stale plan = %v %s", ok, body)
	}
	_, plan = f.copies(t)
	if row := rowOf(plan, "cron"); row == nil || row.Reason != copyReasonApproval {
		t.Fatalf("protected app = %+v", row)
	}
	choice.PlanHash = plan.PlanHash
	if ok, _ := settle(choice); ok || linked("cron")+linked("billing") != 0 {
		t.Fatal("a copy that needs approval was linked")
	}
	choice.Link, choice.Keep = choice.Link[:1], append(choice.Keep, choice.Link[1])
	if ok, body := settle(choice); !ok {
		t.Fatalf("settle = %s", body)
	}
	svc, err := f.db.GetDesiredService(ctx, "billing")
	if err != nil {
		t.Fatal(err)
	}
	if ref := svc.DatabaseEnv["DATABASE_URL"]; ref.Database != "main" || ref.Field != "url" || linked("cron") != 0 {
		t.Errorf("billing link = %+v, cron links = %d", ref, linked("cron"))
	}
	_, plan = f.copies(t)
	if rowOf(plan, "billing") != nil {
		t.Error("a linked variable still counts as a copy")
	}
	if reason, err := (dbRotationGate{f.rt}).Hold(ctx, "main"); err != nil || reason != dbrotate.ReasonCopies {
		t.Errorf("schedule = %q, %v, want it to wait for the copies that were left", reason, err)
	}
}

func TestDatabasePasswordCopies_ReleasedSettingsCount(t *testing.T) {
	ctx := context.Background()
	f := newPasswordCopyFixture(t)
	f.protect(t, "cron")
	f.released(t, "cron", true)
	// The saved link waits for approval, so a restart still brings the copy back.
	if err := f.db.SetServiceDatabaseEnvVar(ctx, "cron", "DB_PASS", &store.DatabaseEnvRef{Database: "main", Field: "password"}); err != nil {
		t.Fatal(err)
	}
	_, plan := f.copies(t)
	if row := rowOf(plan, "cron"); row == nil || row.Key != "DB_PASS" || row.Reason != copyReasonApproval || row.Field != "" {
		t.Fatalf("released copy = %+v, want it listed as one that can only be left", row)
	}
	if reason, err := (dbRotationGate{f.rt}).Hold(ctx, "main"); err != nil || reason != dbrotate.ReasonProtected {
		t.Errorf("schedule = %q, %v, want it to wait for the approval", reason, err)
	}
}

func TestDatabasePasswordRotation_RefusesProtectedDependent(t *testing.T) {
	ctx := context.Background()
	f := newPasswordCopyFixture(t)
	if err := f.db.SetServiceDatabaseEnvVar(ctx, "reader", "DATABASE_URL", &store.DatabaseEnvRef{Database: "main", Field: "url"}); err != nil {
		t.Fatal(err)
	}
	refused := func() (bool, string) {
		rec := httptest.NewRecorder()
		return f.rt.refuseHeldDependents(rec, authedRequest(t, f.cookie, http.MethodPost, "/", ""), "main"), rec.Body.String()
	}
	if got, body := refused(); got {
		t.Fatalf("an unprotected app was refused: %s", body)
	}
	if err := f.db.SetAppProtection(ctx, "reader", "do not touch", "alice"); err != nil {
		t.Fatal(err)
	}
	if got, body := refused(); !got || !strings.Contains(body, passwordCopiesCodeProtected) || !strings.Contains(body, "reader") {
		t.Fatalf("protected app = %v %s", got, body)
	}
}

func TestDatabaseRotationAttention(t *testing.T) {
	t.Parallel()
	for reason, rec := range map[string]store.DatabasePasswordRotation{
		rotationItemCopies: {IntervalDays: 90, State: store.DBPasswordRotationIdle, LastError: dbrotate.ReasonCopies},
		"":                 {State: store.DBPasswordRotationIdle, LastError: dbrotate.ReasonCopies},
		rotationItemFailed: {State: store.DBPasswordRotationFailed, LastError: dbrotate.ReasonVerifyFailed},
		rotationItemStuck:  {State: store.DBPasswordRotationPending, LastError: dbrotate.ReasonUnresolved},
	} {
		if got := rotationItemReason(rec); got != reason {
			t.Errorf("rotationItemReason(%+v) = %q, want %q", rec, got, reason)
		}
	}
}
