package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/oncall"
	"github.com/glincker/levelrail/internal/store"
)

func TestOnCallCheckReportsRemovedPersonWithoutExtraDetail(t *testing.T) {
	db := openTestDB(t)
	adb := newTestAlertingDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithNotificationChannels(adb))
	admin := loginTestSession(t, rt, db)
	ann := storeUserForTest(t, db, "ann@example.test")
	reader := storeUserWithAbilitiesForTest(t, db, "reader@example.test", []string{AbilityRead})

	if err := db.SaveOnCallSchedule(context.Background(), store.OnCallSchedule{ID: "oc_1", Name: "Payments", Timezone: "UTC",
		Handoff: "daily", HandoffTime: "09:00", StartDate: "2026-01-05", Enabled: true,
		Members: []store.OnCallMember{{UserID: ann.ID}, {UserID: "user_gone"}},
		Steps:   []store.OnCallStep{{Target: oncall.TargetOnCall}}}); err != nil {
		t.Fatal(err)
	}

	for _, cookie := range []*http.Cookie{admin, sessionCookieForTest(t, rt, reader.ID)} {
		rec := apiDo(t, rt, cookie, http.MethodGet, "/api/v1/oncall/schedules/oc_1/check?days=7", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body)
		}
		var got oncall.Report
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Verdict != oncall.VerdictNobody || !strings.Contains(rec.Body.String(), "user_gone") {
			t.Errorf("report = %s", rec.Body)
		}
		if strings.Contains(rec.Body.String(), "@example.test") {
			t.Errorf("report leaks an address: %s", rec.Body)
		}
	}
	if rec := apiDo(t, rt, admin, http.MethodGet, "/api/v1/oncall/check?days=500", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("days=500 status = %d, want 400", rec.Code)
	}
}
