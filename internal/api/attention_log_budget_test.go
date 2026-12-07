package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/telemetry"
)

type fakeUsageStore struct {
	LogBudgetStore
	entries []telemetry.LogUsage
}

func (f fakeUsageStore) LogUsageAll(context.Context, time.Time, int64) ([]telemetry.LogUsage, error) {
	return f.entries, nil
}

func TestLogBudgetAttention_WarnsAtShare(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	const mb = 1 << 20
	rt.logBudgets = fakeUsageStore{entries: []telemetry.LogUsage{
		{ResourceID: "service:hot", Bytes: 95 * mb, BudgetBytes: 100 * mb},
		{ResourceID: "service:calm", Bytes: 50 * mb, BudgetBytes: 100 * mb},
		{ResourceID: "service:free", Bytes: 500 * mb, BudgetBytes: 0},
	}}
	r := authedRequest(t, loginTestSession(t, rt, db), "GET", "/api/v1/attention", "")
	items := rt.logBudgetAttentionItems(r, []string{AbilityRead})
	if len(items) != 1 || items[0].Subject != "hot" || items[0].Title == "" {
		t.Fatalf("items = %+v, want only hot", items)
	}
	if got := rt.logBudgetAttentionItems(r, nil); len(got) != 0 {
		t.Fatalf("no read ability = %d items", len(got))
	}
}
