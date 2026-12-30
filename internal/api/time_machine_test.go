package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/store"
)

type tmDoer func(ctx context.Context, method, path string, body, out any) error

func (f tmDoer) Do(ctx context.Context, method, path string, body, out any) error {
	return f(ctx, method, path, body, out)
}

func tmCall(t *testing.T, rt *Router, cookie *http.Cookie, method, path, body string, want int, out any) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
	if rec.Code != want {
		t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
	}
}

func tmSeed(t *testing.T, db *store.DB, name, image string, env map[string]string) {
	t.Helper()
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: name, Image: image, Port: 3000, Env: env}); err != nil {
		t.Fatalf("seed %s: %v", name, err)
	}
}

func tmSave(t *testing.T, rt *Router, cookie *http.Cookie) int64 {
	t.Helper()
	var s struct {
		ID int64 `json:"id"`
	}
	tmCall(t, rt, cookie, http.MethodPost, "/api/v1/time-machine", `{"label":"x"}`, http.StatusCreated, &s)
	return s.ID
}

func TestTimeMachine_UnchangedStateStoresNothing(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	tmSeed(t, db, "web", "img:v1", nil)
	ctx := context.Background()
	first, err := rt.takeSnapshot(ctx, snapshotRequest{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := rt.takeSnapshot(ctx, snapshotRequest{})
	if err != nil || second.ID != first.ID {
		t.Fatalf("unchanged state stored a row: %d then %d, %v", first.ID, second.ID, err)
	}
	tmSeed(t, db, "web", "img:v2", nil)
	third, err := rt.takeSnapshot(ctx, snapshotRequest{})
	if err != nil || third.ID == first.ID || !strings.Contains(third.Changes, `"changed":1`) {
		t.Fatalf("change not recorded: %+v %v", third.Changes, err)
	}
}

func TestTimeMachine_UnreadableKindIsNotARemoval(t *testing.T) {
	t.Parallel()
	tracked := &iac.TrackedDoer{Doer: tmDoer(func(_ context.Context, _, _ string, _, _ any) error {
		return &iac.StatusError{Status: http.StatusForbidden}
	})}
	_ = tracked.Do(context.Background(), http.MethodGet, "/api/v1/databases", nil, nil)
	unreadable, denied, err := tracked.Result()
	if err != nil || len(unreadable) != 1 || len(denied) != 1 || unreadable[0] != iac.KindDatabase {
		t.Fatalf("result = %v %v %v", unreadable, denied, err)
	}
	old := []iac.ExportFile{{Name: "database-db.yaml", Kind: iac.KindDatabase, Content: "version: 1\nkind: Database\nmetadata:\n  name: db\n"}}
	diff, err := iac.DiffFiles(old, nil, kindSet(unreadable))
	if err != nil || len(diff) != 0 {
		t.Fatalf("unreadable kind diffed: %+v %v", diff, err)
	}
}

func TestTimeMachine_PartialReadFails(t *testing.T) {
	t.Parallel()
	tracked := &iac.TrackedDoer{Doer: tmDoer(func(_ context.Context, _, _ string, _, _ any) error {
		return &iac.StatusError{Status: http.StatusInternalServerError}
	})}
	_ = tracked.Do(context.Background(), http.MethodGet, "/api/v1/monitors", nil, nil)
	if _, _, err := tracked.Result(); err == nil {
		t.Fatal("a failed read must make the export partial")
	}
}

func TestTimeMachine_RestorePlanHasNoEnvAndListsCreatedSince(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	tmSeed(t, db, "web", "img:v1", map[string]string{"GREETING": "hello-value", "GONE": "gone-value"})
	id := tmSave(t, rt, cookie)
	tmSeed(t, db, "web", "img:v2", map[string]string{"GREETING": "hello-value"})
	tmSeed(t, db, "later", "img:v1", nil)

	base := "/api/v1/time-machine/" + strconv.FormatInt(id, 10)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, base+"/plan", `{}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("plan: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, leak := range []string{"env.GREETING", "env.GONE", "hello-value", "gone-value"} {
		if strings.Contains(body, leak) {
			t.Errorf("plan mentions %q: %s", leak, body)
		}
	}
	var out restorePlanResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Notes) != 1 || out.Notes[0].Code != restoreNoteEnvMissing || out.Notes[0].Detail != "GONE" {
		t.Errorf("notes = %+v", out.Notes)
	}
	if len(out.CreatedSince) != 1 || out.CreatedSince[0].Name != "later" {
		t.Errorf("created since = %+v", out.CreatedSince)
	}

	var restored restoreResponse
	tmCall(t, rt, cookie, http.MethodPost, base+"/restore", `{"expected_plan_hash":"`+out.Plan.Hash+`"}`, http.StatusOK, &restored)
	if restored.BeforeSnapshotID <= id {
		t.Errorf("before snapshot = %d", restored.BeforeSnapshotID)
	}
	if _, err := db.GetDesiredService(context.Background(), "later"); err != nil {
		t.Errorf("an app created since was deleted: %v", err)
	}
	got, err := db.GetDesiredService(context.Background(), "web")
	if err != nil || got.Image != "img:v1" || got.Env["GREETING"] != "hello-value" {
		t.Errorf("web after restore: %q %v %v", got.Image, got.Env, err)
	}
}

func TestTimeMachine_RestoreRefusals(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	tmSeed(t, db, "web", "img:v1", nil)
	id := tmSave(t, rt, cookie)
	tmSeed(t, db, "web", "img:v2", nil)
	path := "/api/v1/time-machine/" + strconv.FormatInt(id, 10) + "/restore"

	tmCall(t, rt, cookie, http.MethodPost, path, `{}`, http.StatusBadRequest, nil)
	tmCall(t, rt, cookie, http.MethodPost, path, `{"expected_plan_hash":"v2:wrong"}`, http.StatusConflict, nil)
	got, err := db.GetDesiredService(context.Background(), "web")
	if err != nil || got.Image != "img:v2" {
		t.Fatalf("a refused restore changed the app: %q %v", got.Image, err)
	}
}

func TestTimeMachine_RestoreStopsOnStackOwnershipAndFailedSnapshot(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	tmSeed(t, db, "web", "img:v1", nil)
	id := tmSave(t, rt, cookie)
	tmSeed(t, db, "web", "img:v2", nil)
	base := "/api/v1/time-machine/" + strconv.FormatInt(id, 10)
	var plan restorePlanResponse
	tmCall(t, rt, cookie, http.MethodPost, base+"/plan", `{}`, http.StatusOK, &plan)
	body := `{"expected_plan_hash":"` + plan.Plan.Hash + `"}`

	rec := httptest.NewRecorder()
	req := authedRequest(t, cookie, http.MethodPost, base+"/restore", body)
	req.SetPathValue("id", strconv.FormatInt(id, 10))
	in, ok := rt.restoreInput(rec, req, nil)
	if !ok {
		t.Fatalf("restore input: %s", rec.Body.String())
	}
	wrote := false
	if _, ok := rt.applyIaCRequest(rec, req, in.req, func() bool { wrote = true; return false }); ok || !wrote {
		t.Fatal("a failed snapshot must stop the restore")
	}
	if got, _ := db.GetDesiredService(ctx, "web"); got.Image != "img:v2" {
		t.Fatalf("image after failed snapshot = %q", got.Image)
	}

	stack, err := db.CreateStack(ctx, store.StackRecord{Name: "infra", Scope: store.StackScopeInstall, CreatedBy: "t"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertStackResource(ctx, store.StackLedgerEntry{StackID: stack.ID, Kind: string(iac.KindApp), Key: ledgerKeyOf(iac.KindApp, "web")}); err != nil {
		t.Fatal(err)
	}
	tmCall(t, rt, cookie, http.MethodPost, base+"/restore", body, http.StatusConflict, nil)
	if got, _ := db.GetDesiredService(ctx, "web"); got.Image != "img:v2" {
		t.Fatalf("stack owned app was changed: %q", got.Image)
	}
}

type tmBrokenStore struct{ *store.DB }

func (tmBrokenStore) LatestServerSnapshot(context.Context) (store.ServerSnapshot, error) {
	return store.ServerSnapshot{}, errors.New("disk trouble")
}

func TestTimeMachine_FailureIsReportedAndCleared(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	list := func() snapshotListResponse {
		var out snapshotListResponse
		tmCall(t, rt, cookie, http.MethodGet, "/api/v1/time-machine", "", http.StatusOK, &out)
		return out
	}
	rt.apps = tmBrokenStore{db}
	if _, err := rt.takeSnapshot(context.Background(), snapshotRequest{}); err == nil {
		t.Fatal("capture should fail")
	}
	if got := list().LastError; got == nil || got.At == "" || strings.Contains(got.Message, "disk trouble") {
		t.Fatalf("last_error = %+v", got)
	}
	rt.apps = db
	if _, err := rt.takeSnapshot(context.Background(), snapshotRequest{}); err != nil {
		t.Fatal(err)
	}
	if got := list().LastError; got != nil {
		t.Fatalf("not cleared: %+v", got)
	}
	if got := nextRetryPause(40*time.Second, time.Second, time.Minute); got != time.Minute {
		t.Errorf("pause = %v", got)
	}
}

func TestTimeMachine_RestoreUsesUndoForADeletedApp(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	tmSeed(t, db, "web", "img:v1", map[string]string{"GREETING": "hello-value"})
	id := tmSave(t, rt, cookie)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/web", ""))
	if rec.Code >= 300 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}

	base := "/api/v1/time-machine/" + strconv.FormatInt(id, 10)
	var plan restorePlanResponse
	tmCall(t, rt, cookie, http.MethodPost, base+"/plan", `{}`, http.StatusOK, &plan)
	if len(plan.Notes) != 1 || plan.Notes[0].Code != restoreNoteUndo {
		t.Fatalf("notes = %+v", plan.Notes)
	}
	var out restoreResponse
	tmCall(t, rt, cookie, http.MethodPost, base+"/restore", `{"expected_plan_hash":"`+plan.Plan.Hash+`"}`, http.StatusOK, &out)
	got, err := db.GetDesiredService(context.Background(), "web")
	if err != nil || got.Env["GREETING"] != "hello-value" || len(out.Undone) != 1 {
		t.Fatalf("after restore: %v %v %+v", got.Env, err, out.Undone)
	}
}

func TestTimeMachine_RestoreStopsWhenAnotherAppChangedDuringUndo(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	tmSeed(t, db, "web", "img:v1", nil)
	tmSeed(t, db, "api", "img:v1", nil)
	id := strconv.FormatInt(tmSave(t, rt, cookie), 10)
	tmSeed(t, db, "api", "img:v2", nil)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/web", ""))
	if rec.Code >= 300 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req := authedRequest(t, cookie, http.MethodPost, "/api/v1/time-machine/"+id+"/restore", "")
	req.SetPathValue("id", id)
	in, ok := rt.restoreInput(rec, req, nil)
	if !ok || len(in.undo) != 1 {
		t.Fatalf("restore input: %+v %s", in.undo, rec.Body.String())
	}
	in.req.undone = in.undo
	_, ok = rt.applyIaCRequest(rec, req, in.req, func() bool {
		tmSeed(t, db, "api", "img:v3", nil)
		_, undoOK := rt.undoDeleted(rec, req, in.undo)
		return undoOK
	})
	if ok || rec.Code != http.StatusConflict {
		t.Fatalf("applied a plan nobody saw: %d %s", rec.Code, rec.Body.String())
	}
	if got, err := db.GetDesiredService(context.Background(), "api"); err != nil || got.Image != "img:v3" {
		t.Fatalf("api after the refusal: %v %v", got.Image, err)
	}
}
