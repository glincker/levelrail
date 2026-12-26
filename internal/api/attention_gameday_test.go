package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/gameday"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const rehearsalPath = "/api/v1/system/control-plane-dr/gameday"

func newGameDayRouter(t *testing.T, configured bool) (*Router, *store.DB) {
	t.Helper()
	db := openTestDB(t)
	fake := gameDayDR{&fakeDR{status: cpbackup.Status{Enabled: true, Configured: configured, Warnings: []cpbackup.Warning{}}}}
	rt := NewRouter(discardLogger(), testBrand(), db, WithControlPlaneDR(fake, nil), WithRehydrateStore(db))
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	return rt, db
}

func saveRehearsal(t *testing.T, db *store.DB, rep gameday.Report) {
	t.Helper()
	body, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveGameDayRun(context.Background(), store.GameDayRun{
		ID: rep.ID, State: rep.State, StartedAt: rep.StartedAt.Format(time.RFC3339Nano), Report: string(body),
	}); err != nil {
		t.Fatal(err)
	}
}

func getRehearsal(t *testing.T, rt *Router, db *store.DB, query string) gameDayResponse {
	t.Helper()
	rec := drRequest(t, rt, db, http.MethodGet, rehearsalPath+query, "")
	var out gameDayResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != http.StatusOK || err != nil {
		t.Fatalf("status = %d body = %s err %v", rec.Code, rec.Body.String(), err)
	}
	return out
}

func TestGameDay_RestartDuringRunIsInterrupted(t *testing.T) {
	rt, db := newGameDayRouter(t, true)
	start := time.Now().UTC().Add(-time.Hour)
	saveRehearsal(t, db, gameday.Report{ID: "gd-old", State: gameday.StatePassed, StartedAt: start.Add(-time.Hour), FinishedAt: start.Add(-time.Hour)})
	saveRehearsal(t, db, gameday.Report{ID: "gd-cut", State: gameday.StateRunning, StartedAt: start, CurrentStep: "restore_drill"})

	st := getRehearsal(t, rt, db, "?history=5")
	if st.Running || st.Current == nil || st.Current.State != gameday.StateInterrupted || st.Current.CurrentStep != "restore_drill" {
		t.Fatalf("current = %+v running %v, want interrupted", st.Current, st.Running)
	}
	if st.Report == nil || st.Report.ID != "gd-old" {
		t.Fatalf("report = %+v, want the last finished run", st.Report)
	}
	if len(st.History) != 2 || st.History[0].ID != "gd-cut" || st.History[0].State != gameday.StateInterrupted || st.History[1].ID != "gd-old" {
		t.Fatalf("history = %+v", st.History)
	}
	if st := getRehearsal(t, rt, db, "?history=1"); len(st.History) != 1 {
		t.Fatalf("history limit ignored: %+v", st.History)
	}
	if st := getRehearsal(t, rt, db, ""); st.History != nil {
		t.Fatalf("history without asking = %+v", st.History)
	}
	for _, bad := range []string{"0", "x", "101"} {
		if rec := drRequest(t, rt, db, http.MethodGet, rehearsalPath+"?history="+bad, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("history=%s status = %d, want 400", bad, rec.Code)
		}
	}
}

func TestGameDay_RefusesSecondRunAndNonRoot(t *testing.T) {
	rt, db := newGameDayRouter(t, true)
	plain := seedMatrixToken(t, db, "rehearsal-writer", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive})
	for method, want := range map[string]int{http.MethodPost: http.StatusForbidden, http.MethodGet: http.StatusOK} {
		req := httptest.NewRequest(method, rehearsalPath, nil)
		bearer(plain)(req)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("%s without root = %d, want %d", method, rec.Code, want)
		}
	}

	gameDayBusy.Store(true)
	defer gameDayBusy.Store(false)
	if rec := drRequest(t, rt, db, http.MethodPost, rehearsalPath, ""); rec.Code != http.StatusConflict {
		t.Fatalf("second start = %d, want 409", rec.Code)
	}
	runs, err := db.ListGameDayRuns(context.Background(), 5)
	if err != nil || len(runs) != 0 {
		t.Fatalf("a refused start left rows: %+v err %v", runs, err)
	}
}

func TestGameDayError_HasReasonAndNoRawText(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("bucket private-name: %w", cpbackup.ErrNoBackups), gameday.ReasonNoBackup},
		{fmt.Errorf("bucket private-name: %w", cpbackup.ErrChecksumMismatch), gameday.ReasonBackupDamaged},
		{fmt.Errorf("bucket private-name: %w", cpbackup.ErrWrongIdentity), gameday.ReasonKeyWrong},
		{errors.New("bucket private-name refused"), gameday.ReasonCouldNotRun},
	} {
		got := gameDayError("restore drill", tc.err)
		var se *gameday.StepError
		if !errors.As(got, &se) || se.Reason != tc.want || strings.Contains(got.Error(), "private-name") {
			t.Errorf("gameDayError(%v) = %#v, want reason %s without raw text", tc.err, got, tc.want)
		}
	}
}

func TestRehearsalAttention(t *testing.T) {
	now := time.Now().UTC()
	no := false
	fresh, old := now.Add(-time.Hour), now.Add(-200*24*time.Hour)
	for _, tc := range []struct {
		name       string
		rep        *gameday.Report
		configured bool
		abilities  []string
		want       string
	}{
		{"never run", nil, true, []string{AbilityRoot}, ""},
		{"passed", &gameday.Report{State: gameday.StatePassed, FinishedAt: fresh}, true, []string{AbilityRoot}, ""},
		{"failed", &gameday.Report{State: gameday.StateFailed, Failures: 1, FinishedAt: fresh}, true, []string{AbilityRoot}, "failed"},
		{"over target", &gameday.Report{State: gameday.StatePassed, RTOMet: &no, FinishedAt: fresh}, true, []string{AbilityRoot}, "over_target"},
		{"stale", &gameday.Report{State: gameday.StatePassed, FinishedAt: old}, true, []string{AbilityRoot}, "stale"},
		{"backups not set up", &gameday.Report{State: gameday.StateFailed, FinishedAt: fresh}, false, []string{AbilityRoot}, ""},
		{"not root", &gameday.Report{State: gameday.StateFailed, FinishedAt: fresh}, true, []string{AbilityRead, AbilityWriteSensitive}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db := newGameDayRouter(t, tc.configured)
			if tc.rep != nil {
				tc.rep.ID, tc.rep.StartedAt = "gd-x", tc.rep.FinishedAt
				saveRehearsal(t, db, *tc.rep)
			}
			r := asInstanceCaller(httptest.NewRequest(http.MethodGet, "/api/v1/attention/feed", nil))
			items := rt.rehearsalAttentionItems(r, tc.abilities, now)
			got := ""
			if len(items) > 0 {
				got = items[0].Params["state"]
			}
			if len(items) > 1 || got != tc.want {
				t.Fatalf("items = %+v, want state %q", items, tc.want)
			}
		})
	}
}

func TestGameDay_OldDrillDetailIsHidden(t *testing.T) {
	rt, db := newGameDayRouter(t, true)
	at := time.Now().UTC().Add(-time.Hour)
	saveRehearsal(t, db, gameday.Report{ID: "gd-old", State: gameday.StatePassed, StartedAt: at, FinishedAt: at, Steps: []gameday.Step{
		{Name: "preflight", Status: gameday.StatusPass, Detail: "3 backups"},
		{Name: gameDayDrillStep, Status: gameday.StatusPass, Detail: "restored private-object.db.age"},
	}})
	st := getRehearsal(t, rt, db, "?history=5")
	if st.Report == nil || len(st.History) != 1 {
		t.Fatalf("status = %+v", st)
	}
	for _, rep := range []gameday.Report{*st.Report, st.History[0]} {
		if rep.Steps[0].Detail != "3 backups" || rep.Steps[1].Detail != "" {
			t.Errorf("steps = %+v, want only the drill detail blank", rep.Steps)
		}
	}
}
