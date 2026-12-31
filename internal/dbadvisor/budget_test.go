package dbadvisor

import (
	"strings"
	"testing"
)

func TestConnectionBudget(t *testing.T) {
	base := ConnectionBudget{Database: "main", Engine: "postgres", Via: "direct", Limit: 100, Reserved: 3}
	if n := PoolSizeFromEnv(map[string]string{"DB_POOL": "20", "DATABASE_POOL_SIZE": "nope"}); n != 20 {
		t.Fatalf("pool size = %d", n)
	}
	for _, tt := range []struct {
		name   string
		this   BudgetApp
		others []BudgetApp
		status string
		says   string
	}{
		{"fits", BudgetApp{2, 10}, []BudgetApp{{1, 10}}, BudgetOK, "30 of 97"},
		{"over suggests pooler", BudgetApp{10, 10}, nil, BudgetOver, "pooler enable main"},
		{"unknown is said", BudgetApp{2, 0}, []BudgetApp{{1, 10}}, BudgetUnknown, "pool size unknown"},
		{"known part already over", BudgetApp{10, 10}, []BudgetApp{{1, 0}}, BudgetOver, "not counted"},
		{"stopped app is not unknown", BudgetApp{1, 10}, []BudgetApp{{0, 0}}, BudgetOK, "10 of 97"},
	} {
		got := base.Fill(tt.this, tt.others)
		if got.Status != tt.status || !strings.Contains(got.Message, tt.says) {
			t.Errorf("%s: status=%s message=%q", tt.name, got.Status, got.Message)
		}
	}
}
