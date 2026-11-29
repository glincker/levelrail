package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploywhy"
	"github.com/glincker/levelrail/internal/store"
)

func TestWhyNamesWhoChangedEnvAndBrokenContractKeysOnly(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.ReplaceEnvContract(ctx, "web", []store.EnvContractRule{{Key: "DATABASE_URL", Required: true}}); err != nil {
		t.Fatal(err)
	}
	planted := "planted-value-" + time.Now().Format("150405")
	start := time.Now().Add(-time.Minute)
	goodSnap := store.DeployAttemptSnapshot{Port: 3000, Env: []store.DeployAttemptEnvKey{{Key: "MODE", Kind: store.DeployAttemptEnvKindLiteral, Value: "a"}}}
	badSnap := store.DeployAttemptSnapshot{Port: 3000, Env: []store.DeployAttemptEnvKey{{Key: "MODE", Kind: store.DeployAttemptEnvKindLiteral, Value: planted}}}
	for _, a := range []store.DeployAttempt{
		{ID: "good", ServiceName: "web", Image: "img:1", Source: store.DeployAttemptSourceGitPush, Status: store.DeployAttemptStatusRunning, StartedAt: start, Snapshot: goodSnap},
		{ID: "bad", ServiceName: "web", Image: "img:1", Source: store.DeployAttemptSourceGitPush, Status: store.DeployAttemptStatusRunning, StartedAt: start.Add(3 * time.Minute), Snapshot: badSnap},
	} {
		if err := db.SaveDeployAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.FinishDeployAttempt(ctx, "good", store.DeployAttemptStatusSucceeded, start.Add(time.Second), ""); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishDeployAttempt(ctx, "bad", store.DeployAttemptStatusFailed, start.Add(4*time.Minute), "boom"); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordEnvChanges(ctx, "web", "alice", "api", []store.EnvChange{{Key: "MODE", Action: store.EnvChangeChanged}}); err != nil {
		t.Fatal(err)
	}
	get := func(mutate func(*http.Request)) deploywhy.Report {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/deploys/bad/why", nil)
		mutate(req)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), planted) {
			t.Fatalf("value leaked: %s", rec.Body)
		}
		var rep deploywhy.Report
		if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
			t.Fatal(err)
		}
		return rep
	}
	cookie := loginTestSession(t, rt, db)
	rep := get(func(r *http.Request) { r.AddCookie(cookie) })
	if len(rep.Changes.EnvBy) != 1 || rep.Changes.EnvBy[0].Key != "MODE" || rep.Changes.EnvBy[0].Actor != "alice" {
		t.Fatalf("env_by = %+v", rep.Changes.EnvBy)
	}
	if len(rep.EnvHints) != 1 || rep.EnvHints[0].Key != "DATABASE_URL" {
		t.Fatalf("env_hints = %+v", rep.EnvHints)
	}
	tok := seedMatrixToken(t, db, "why-env-tok", []string{AbilityRead})
	low := get(bearer(tok))
	if len(low.Changes.EnvBy) != 0 || len(low.EnvHints) != 0 {
		t.Fatalf("caller without read:sensitive got names: %+v %+v", low.Changes.EnvBy, low.EnvHints)
	}
}
