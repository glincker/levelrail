package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
)

const legacyRawErr = `Post "https://hooks.example.com/services/LEGACYTOK?k=v": dial tcp: refused`

func seedLegacyRawError(t *testing.T, adb *alerting.DB) {
	t.Helper()
	ctx := context.Background()
	if err := adb.RecordHistory(ctx, alerting.HistoryEntry{At: time.Now().Add(-time.Minute), RuleID: "rl", RuleName: "cpu",
		Severity: alerting.SeverityCritical, Event: alerting.EventFired, Outcome: alerting.OutcomeFailed}); err != nil {
		t.Fatal(err)
	}
	// Simulates a row written before write-time redaction existed.
	if _, err := adb.ExecContext(ctx, `UPDATE alert_history SET error = ? WHERE rule_id = 'rl'`, legacyRawErr); err != nil {
		t.Fatal(err)
	}
}

func assertRedactedBody(t *testing.T, body string) {
	t.Helper()
	if strings.Contains(body, "LEGACYTOK") || strings.Contains(body, "hooks.example.com") || !strings.Contains(body, "refused") {
		t.Fatalf("legacy error not redacted: %s", body)
	}
}

func TestAlertHistoryRedactsLegacyRawErrors(t *testing.T) {
	rt, _, adb, cookie := newNoiseRouter(t)
	seedLegacyRawError(t, adb)
	rec := apiDo(t, rt, cookie, http.MethodGet, "/api/v1/alert-history", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	assertRedactedBody(t, rec.Body.String())
}

func TestInboxRedactsLegacyRawErrors(t *testing.T) {
	rt, adb, cookie := newInboxRouter(t)
	seedLegacyRawError(t, adb)
	rec := apiDo(t, rt, cookie, http.MethodGet, "/api/v1/inbox", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	assertRedactedBody(t, rec.Body.String())
}
