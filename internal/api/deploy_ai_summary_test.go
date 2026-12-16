package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/failsummary"
	"github.com/glincker/levelrail/internal/store"
)

type fakeDeployAISummaries struct {
	rows map[string]store.DeployAISummary
	got  []failsummary.Input
}

func (f *fakeDeployAISummaries) Availability(context.Context) failsummary.Availability {
	return failsummary.Availability{Enabled: true, Configured: true}
}

func (f *fakeDeployAISummaries) Get(_ context.Context, id string) (*store.DeployAISummary, error) {
	if r, ok := f.rows[id]; ok {
		return &r, nil
	}
	return nil, nil
}

func (f *fakeDeployAISummaries) Summarize(_ context.Context, in failsummary.Input) (failsummary.Result, error) {
	f.got = append(f.got, in)
	s := store.DeployAISummary{DeployID: in.DeployID, AppName: in.AppName, Status: store.DeployAISummaryReady, Cause: "bad port"}
	f.rows[in.DeployID] = s
	return failsummary.Result{Reason: core.FailureSummaryRun, Summary: &s}, nil
}

func TestDeployAISummaryRoutes(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-time.Hour)
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "bad", ServiceName: "web", Image: "img:2", Source: store.DeployAttemptSourceGitPush, Status: store.DeployAttemptStatusRunning, StartedAt: start}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishDeployAttempt(ctx, "bad", store.DeployAttemptStatusFailed, start.Add(time.Minute), "boom"); err != nil {
		t.Fatal(err)
	}
	do := func(method, tok string) (int, deployAISummaryResponse) {
		req := httptest.NewRequest(method, "/api/v1/deploys/bad/ai-summary", nil)
		bearer(tok)(req)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		var body deployAISummaryResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return rec.Code, body
	}
	reader := seedMatrixToken(t, db, "ais-read", []string{AbilityRead})
	if code, _ := do(http.MethodGet, reader); code != http.StatusNotImplemented {
		t.Fatalf("unwired GET = %d, want 501", code)
	}
	fake := &fakeDeployAISummaries{rows: map[string]store.DeployAISummary{}}
	rt.deployAISummaries = fake
	if code, body := do(http.MethodGet, reader); code != http.StatusOK || body.State != "none" || !body.Failed || body.Summary != nil {
		t.Fatalf("GET before summary = %d %+v", code, body)
	}
	if code, _ := do(http.MethodPost, reader); code != http.StatusForbidden {
		t.Fatalf("read token POST = %d, want 403", code)
	}
	deployer := seedMatrixToken(t, db, "ais-deploy", []string{AbilityRead, AbilityDeploy})
	code, body := do(http.MethodPost, deployer)
	if code != http.StatusOK || body.State != store.DeployAISummaryReady || body.Summary == nil || body.Summary.Cause != "bad port" {
		t.Fatalf("POST = %d %+v", code, body)
	}
	if len(fake.got) != 1 || !fake.got[0].Force || !fake.got[0].Failed || fake.got[0].Error != "boom" || fake.got[0].AppName != "web" {
		t.Fatalf("summarize input = %+v", fake.got)
	}
	if code, body := do(http.MethodGet, reader); code != http.StatusOK || body.State != store.DeployAISummaryReady {
		t.Fatalf("GET after summary = %d %+v", code, body)
	}
	denied := seedMatrixToken(t, db, "ais-denied", []string{AbilityRead, AbilityDeploy})
	attachTestPolicy(t, db, "deny-web-deploy", "Deny", AbilityDeploy, "app:web", store.PrincipalTypeToken, "ais-denied")
	if code, _ := do(http.MethodPost, denied); code != http.StatusForbidden || len(fake.got) != 1 {
		t.Fatalf("POST with deploy denied on the app = %d, summarize calls %d", code, len(fake.got))
	}
}
