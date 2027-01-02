package e2e

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// liveCreatePostgres returns once the engine inside answers a query.
func liveCreatePostgres(t *testing.T, cp *liveCP, base string) string {
	t.Helper()
	db := cp.name(base)
	cp.must(t, http.MethodPost, "/api/v1/databases", map[string]any{"name": db, "engine": "postgres"}, nil)
	cp.waitReady(t, "/api/v1/databases/"+db+"/status")
	liveEventually(t, liveDeployWait, "postgres to accept queries", func() (bool, string) {
		code, body := cp.json(t, http.MethodPost, "/api/v1/databases/"+db+"/query", map[string]any{"sql": "SELECT 1"})
		return code == http.StatusOK, string(body)
	})
	return db
}

func TestDatabaseReportSchema_Live(t *testing.T) {
	cp := startLiveCP(t)
	db := liveCreatePostgres(t, cp, "dbrep")
	base := "/api/v1/databases/" + db
	cp.must(t, http.MethodPost, base+"/query/write", map[string]any{
		"sql": "CREATE TABLE levelrail_test_orders (id serial PRIMARY KEY, customer_note text NOT NULL)", "confirm": db,
	}, nil)

	for format, wants := range map[string][]string{
		"markdown": {"levelrail_test_orders", "customer_note"},
		"mermaid":  {"erDiagram", "levelrail_test_orders", "customer_note"},
	} {
		code, body := cp.do(t, http.MethodGet, base+"/schema/export?format="+format, "", nil)
		if code != http.StatusOK {
			t.Fatalf("schema %s: status %d: %s", format, code, body)
		}
		for _, want := range wants {
			if !strings.Contains(string(body), want) {
				t.Errorf("schema %s lacks %q: %s", format, want, body)
			}
		}
	}

	var report struct {
		Database    string          `json:"database"`
		Engine      string          `json:"engine"`
		GeneratedAt string          `json:"generated_at"`
		Size        json.RawMessage `json:"size"`
	}
	cp.must(t, http.MethodGet, base+"/report?format=json", nil, &report)
	if report.Database != db || report.Engine != "postgres" || report.GeneratedAt == "" {
		t.Errorf("report = %+v, want database %s on postgres with a timestamp", report, db)
	}
	if len(report.Size) == 0 || string(report.Size) == "null" {
		t.Error("report has no size section for a running database")
	}
	code, body := cp.do(t, http.MethodGet, base+"/report?format=markdown", "", nil)
	if code != http.StatusOK || !strings.Contains(string(body), db) {
		t.Errorf("markdown report: status %d, want 200 naming %s: %s", code, db, body)
	}
}
