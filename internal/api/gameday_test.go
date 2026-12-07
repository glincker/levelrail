package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/gameday"
)

type gameDayDR struct{ *fakeDR }

func (gameDayDR) GameDayPreflight(context.Context, int, int) (cpbackup.PreflightResult, error) {
	return cpbackup.PreflightResult{Total: 1, KeyCheck: cpbackup.KeyOpens, Snapshots: []cpbackup.PreflightSnapshot{{Key: "k", AgeSeconds: 90}}}, nil
}

func (gameDayDR) RunDrill(context.Context) (cpbackup.DrillResult, error) {
	return cpbackup.DrillResult{OK: true, Detail: "restored"}, nil
}

func TestGameDay_RunsStepsAndSurfacesOnDRStatus(t *testing.T) {
	db := openTestDB(t)
	fake := gameDayDR{&fakeDR{status: cpbackup.Status{Enabled: true, Warnings: []cpbackup.Warning{}}}}
	rt := NewRouter(discardLogger(), testBrand(), db, WithControlPlaneDR(fake, nil), WithRehydrateStore(db))
	const path = "/api/v1/system/control-plane-dr/gameday"

	if rec := drRequest(t, rt, db, http.MethodPost, path, ""); rec.Code != http.StatusAccepted {
		t.Fatalf("start status = %d body = %s", rec.Code, rec.Body.String())
	}
	var st gameDayResponse
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		rec := drRequest(t, rt, db, http.MethodGet, path, "")
		if err := json.Unmarshal(rec.Body.Bytes(), &st); rec.Code != http.StatusOK || err != nil {
			t.Fatalf("get status = %d body = %s", rec.Code, rec.Body.String())
		}
		if !st.Running && st.Report != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st.Report == nil || len(st.Report.Steps) != 3 {
		t.Fatalf("report = %+v", st.Report)
	}
	if st.Report.State != gameday.StatePassed || st.Report.MeasuredRPOSeconds == nil {
		t.Fatalf("state = %s rpo = %v steps = %+v", st.Report.State, st.Report.MeasuredRPOSeconds, st.Report.Steps)
	}

	rec := drRequest(t, rt, db, http.MethodGet, "/api/v1/system/control-plane-dr", "")
	var view controlPlaneDRView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil || view.GameDay == nil || view.GameDay.ID != st.Report.ID {
		t.Fatalf("status game_day = %+v err %v", view.GameDay, err)
	}
}

func TestGameDay_NotConfigured(t *testing.T) {
	rt, db := newTestRouter(t)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		if rec := drRequest(t, rt, db, method, "/api/v1/system/control-plane-dr/gameday", ""); rec.Code != http.StatusNotImplemented {
			t.Errorf("%s status = %d, want 501", method, rec.Code)
		}
	}
}
