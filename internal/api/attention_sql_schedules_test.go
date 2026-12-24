package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

func TestSQLSchedule_AttentionAndTimelinePerCaller(t *testing.T) {
	rt, db, _ := newViewerTestRouter(t, store.EnginePostgres)
	ctx := context.Background()
	bootstrapTestAdmin(t, db)
	tokens := map[string]string{
		"owner":   seedMatrixToken(t, db, "owner", []string{AbilityReadSensitive, AbilityRead}),
		"other":   seedMatrixToken(t, db, "other", []string{AbilityReadSensitive, AbilityRead}),
		"admin":   seedMatrixToken(t, db, "admin", []string{AbilityRoot}),
		"demoted": seedMatrixToken(t, db, "demoted", []string{AbilityRead}),
	}
	const marker = "very_private_table"
	seed := func(name string) store.DatabaseSQLSchedule {
		return seedSQLOf(t, db, "owner", name, "select * from "+marker, false)
	}
	unsure, byHand, failing, quiet := seed("unsure"), seed("by-hand"), seed("failing"), seed("quiet")
	seedSQLOf(t, db, "demoted", "lost", "select * from "+marker, false)
	// Paused by hand while its change was still going, which then ended without a clear result.
	inDoubt := seedSQLOf(t, db, "owner", "in-doubt", "delete from "+marker, true)
	doubtful, err := db.ClaimManualDatabaseSQLRun(ctx, inDoubt.ID, time.Now(), 20)
	if err != nil {
		t.Fatal(err)
	}
	for id, why := range map[string]string{inDoubt.ID: sqlSchedulePausedBy, unsure.ID: store.SQLSchedulePausedUnsure, byHand.ID: sqlSchedulePausedBy} {
		if err := db.PauseDatabaseSQLSchedule(ctx, "main", id, why); err != nil {
			t.Fatal(err)
		}
	}
	doubtful.Status, doubtful.FinishedAt = store.SQLRunUnknown, time.Now()
	if err := db.FinishDatabaseSQLRun(ctx, doubtful, 20); err != nil {
		t.Fatal(err)
	}
	for id, failures := range map[string]int{failing.ID: 3, quiet.ID: 2} {
		for i := range failures {
			run, err := db.ClaimManualDatabaseSQLRun(ctx, id, time.Now().Add(time.Duration(i)*time.Second), 20)
			if err != nil {
				t.Fatal(err)
			}
			run.Status, run.FinishedAt = store.SQLRunFailed, time.Now()
			if err := db.FinishDatabaseSQLRun(ctx, run, 20); err != nil {
				t.Fatal(err)
			}
		}
	}
	get := func(who, path string) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		bearer(tokens[who])(req)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s = %d %s", who, path, rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), marker) {
			t.Errorf("%s %s shows the statement: %s", who, path, rec.Body)
		}
		return rec.Body.String()
	}
	wantItems := []string{attention.KindSQLScheduleFailing + ":" + failing.ID, attention.KindSQLSchedulePaused + ":" + unsure.ID, attention.KindSQLSchedulePaused + ":" + inDoubt.ID}
	slices.Sort(wantItems)
	for who, want := range map[string]struct {
		items  []string
		labels []string
	}{
		"owner":   {wantItems, []string{"failing", "quiet"}},
		"admin":   {wantItems, []string{"failing", "lost", "quiet"}},
		"other":   {},
		"demoted": {},
	} {
		var feed attentionFeedResponse
		if err := json.Unmarshal([]byte(get(who, "/api/v1/attention/feed")), &feed); err != nil {
			t.Fatal(err)
		}
		var items []string
		for _, it := range feed.Items {
			if strings.HasPrefix(it.Kind, "sql_schedule_") {
				items = append(items, it.ID)
			}
		}
		slices.Sort(items)
		if !slices.Equal(items, want.items) {
			t.Errorf("%s attention = %v, want %v", who, items, want.items)
		}
		var timeline scheduleOverviewResponse
		if err := json.Unmarshal([]byte(get(who, "/api/v1/schedules?days=2")), &timeline); err != nil {
			t.Fatal(err)
		}
		var labels []string
		for _, e := range timeline.Items {
			if e.Kind == scheduleKindSQL {
				labels = append(labels, e.Label)
			}
		}
		slices.Sort(labels)
		if labels = slices.Compact(labels); !slices.Equal(labels, want.labels) {
			t.Errorf("%s timeline = %v, want %v", who, labels, want.labels)
		}
	}
}
