package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func seedRehearsalBackup(t *testing.T, db *store.DB, id, status string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	stamp := at.UTC().Format(time.RFC3339)
	if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: id, DatabaseName: "main", TargetID: "tgt", ObjectKey: "main/" + id, StartedAt: stamp}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishBackupHistory(ctx, id, status, 1, "", "", stamp); err != nil {
		t.Fatal(err)
	}
}

func newBackupRehearsalRouter(t *testing.T) (*Router, *store.DB, *rehearsalRuntime, *fakeBackupProtection, *http.Cookie) {
	t.Helper()
	rt, db, fake, cookie := newRehearsalRouter(t, nil)
	drills := &fakeBackupProtection{}
	rt.backupProtection = drills
	if err := db.SaveBackupTarget(context.Background(), store.BackupTarget{ID: "tgt", Name: "s3", Provider: store.BackupProviderR2, Endpoint: "https://r2.example.com", Bucket: "b", CreatedAt: "2026-08-14T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	return rt, db, fake, drills, cookie
}

func TestBackupRehearsalRestoresNewestSucceededBackup(t *testing.T) {
	rt, db, fake, drills, cookie := newBackupRehearsalRouter(t)
	now := time.Now().Add(time.Minute)
	seedRehearsalBackup(t, db, "old", store.BackupStatusSucceeded, now)
	seedRehearsalBackup(t, db, "new", store.BackupStatusSucceeded, now.Add(time.Minute))
	seedRehearsalBackup(t, db, "broken", store.BackupStatusFailed, now.Add(2*time.Minute))
	rec := branchDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/"+rehearsalApp(t)+"/migration-rehearsals", `{"source":"backup"}`)
	var got backupRehearsalResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != http.StatusAccepted || err != nil {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	if got.BackupID != "new" || got.Network != "none" || got.DrillID == "" || !slices.Equal(drills.drillCalls, []string{"new"}) {
		t.Fatalf("result = %+v, drills = %v", got, drills.drillCalls)
	}
	rows, err := db.ListAllDatabaseBranches(context.Background())
	if err != nil || len(rows) != 0 || len(fake.specs) != 0 || len(fake.ran) != 0 {
		t.Errorf("the live database was copied or code ran: %v %v %v", rows, fake.specs, err)
	}
}

func TestBackupRehearsalFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		age        time.Duration
		otherProj  bool
		want       int
	}{
		{name: "no backup", body: `{"source":"backup"}`, want: http.StatusNotFound},
		{name: "earlier database", body: `{"source":"backup"}`, age: -24 * time.Hour, want: http.StatusConflict},
		{name: "other project", body: `{"source":"backup"}`, age: time.Minute, otherProj: true, want: http.StatusConflict},
		{name: "command", body: `{"source":"backup","command":"rm -rf /"}`, age: time.Minute, want: http.StatusBadRequest},
		{name: "unknown source", body: `{"source":"live"}`, age: time.Minute, want: http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, _, drills, cookie := newBackupRehearsalRouter(t)
			if tc.age != 0 {
				seedRehearsalBackup(t, db, "b1", store.BackupStatusSucceeded, time.Now().Add(tc.age))
				// An instance id would decide ownership alone, so the age case needs a row without one.
				if tc.age < 0 {
					if _, err := db.ExecContext(context.Background(), `UPDATE backup_history SET instance_id = ''`); err != nil {
						t.Fatal(err)
					}
				}
			}
			if tc.otherProj {
				if err := db.SaveProject(context.Background(), store.Project{ID: "p2", Name: "p2"}); err != nil {
					t.Fatal(err)
				}
				if err := db.UpdateDatabaseProject(context.Background(), "main", "p2"); err != nil {
					t.Fatal(err)
				}
			}
			rec := branchDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/"+rehearsalApp(t)+"/migration-rehearsals", tc.body)
			if rec.Code != tc.want || len(drills.drillCalls) != 0 {
				t.Fatalf("got %d %s, drills = %v", rec.Code, rec.Body, drills.drillCalls)
			}
		})
	}
}

func TestBackupRehearsalRefusesAgentTokens(t *testing.T) {
	rt, db, _, drills, _ := newBackupRehearsalRouter(t)
	seedRehearsalBackup(t, db, "b1", store.BackupStatusSucceeded, time.Now().Add(time.Minute))
	plain := "matrix-secret-rehearse-agent"
	if err := db.SaveAPIToken(context.Background(), store.APIToken{
		ID: "rehearse-agent", Name: "rehearse-agent", TokenHash: hashToken(plain), Abilities: []string{AbilityRoot}, AgentName: "bot",
	}); err != nil {
		t.Fatal(err)
	}
	body := `{"source":"backup"}`
	got := matrixDo(rt, http.MethodPost, "/api/v1/apps/"+rehearsalApp(t)+"/migration-rehearsals", func(r *http.Request) {
		bearer(plain)(r)
		r.Body, r.ContentLength = io.NopCloser(strings.NewReader(body)), int64(len(body))
	})
	if got != http.StatusForbidden || len(drills.drillCalls) != 0 {
		t.Fatalf("got %d, drills = %v", got, drills.drillCalls)
	}
}
