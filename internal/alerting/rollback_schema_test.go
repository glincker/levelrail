package alerting

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type schemaRollbackStore struct {
	*fakeAutoRollbackStore
	rows []store.DatabaseSchemaChange
}

func (s schemaRollbackStore) ListDatabaseSchemaChanges(context.Context, string, int) ([]store.DatabaseSchemaChange, error) {
	return s.rows, nil
}

func TestMaybeAutoRollbackWarnsAboutSchema(t *testing.T) {
	now := time.Now().UTC()
	old, bad := now.Add(-3*time.Hour), now.Add(-time.Hour)
	changes, err := json.Marshal([]map[string]string{{"object": "column", "kind": "removed", "schema": "public", "table": "zzorders", "name": "zztotal"}})
	if err != nil {
		t.Fatal(err)
	}
	st := schemaRollbackStore{
		fakeAutoRollbackStore: &fakeAutoRollbackStore{
			svc: store.DesiredService{
				Name: "web", Image: "web:v2", AutoRollbackOnCrashloop: true,
				DatabaseEnv: map[string]store.DatabaseEnvRef{"DATABASE_URL": {Database: "pg"}},
			},
			attempts: []store.DeployAttempt{
				{Image: "web:v2", Status: store.DeployAttemptStatusSucceeded, StartedAt: bad, FinishedAt: &bad},
				{Image: "web:v1", Status: store.DeployAttemptStatusSucceeded, StartedAt: old, FinishedAt: &old},
			},
		},
		rows: []store.DatabaseSchemaChange{{At: now.Format(time.RFC3339), Changes: string(changes), Deploys: "[]"}},
	}

	prev := JudgeSchemaChanges
	t.Cleanup(func() { JudgeSchemaChanges = prev })
	JudgeSchemaChanges = func(rows []store.DatabaseSchemaChange, app string, since, _ time.Time) (int, error) {
		if app != "web" || !since.Equal(old) {
			t.Errorf("judged app %q since %v, want web since %v", app, since, old)
		}
		return len(rows), nil
	}

	warning := MaybeAutoRollback(context.Background(), st, &fakeAutoRollbackNudger{}, nil, "service:web", nil)

	if len(st.savedServices) != 1 || st.savedServices[0].Image != "web:v1" {
		t.Fatalf("savedServices = %+v, the warning must not block the rollback", st.savedServices)
	}
	if !strings.Contains(warning, "1 breaking changes in 1 databases") || strings.Contains(warning, "zz") {
		t.Errorf("warning = %q, want counts and no table or column name", warning)
	}
}

func TestRollbackSchemaWarningWithoutJudge(t *testing.T) {
	prev := JudgeSchemaChanges
	t.Cleanup(func() { JudgeSchemaChanges = prev })
	JudgeSchemaChanges = nil
	now := time.Now().UTC()
	st := schemaRollbackStore{fakeAutoRollbackStore: &fakeAutoRollbackStore{}, rows: []store.DatabaseSchemaChange{{At: now.Format(time.RFC3339)}}}
	svc := store.DesiredService{Name: "web", DatabaseEnv: map[string]store.DatabaseEnvRef{"DATABASE_URL": {Database: "pg"}}}
	attempts := []store.DeployAttempt{{Image: "web:v1", Status: store.DeployAttemptStatusSucceeded, StartedAt: now}}
	if got := rollbackSchemaWarning(context.Background(), st, svc, attempts, "web:v1", slog.Default()); got != "" {
		t.Errorf("warning = %q, want none", got)
	}
}
