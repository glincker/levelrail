package main

import (
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/dbadvisor"
)

// Built from the real builders, so a reworded suggestion cannot silently break --sql.
func TestAdvisorStatement(t *testing.T) {
	th := dbadvisor.Thresholds{SeqScanMinRows: 1, SeqScanRatioPercent: 1, DeadTuplePercent: 1}
	table := []dbadvisor.TableStatRow{{Schema: "public", Table: "orders", LiveTup: 100, DeadTup: 50, SeqScan: 10, SeqTupRead: 1000}}
	cases := []struct {
		name     string
		findings []dbadvisor.Finding
		want     string
	}{
		{"unused index", dbadvisor.BuildUnusedIndexes([]dbadvisor.UnusedIndexRow{{Schema: "public", Index: "a;b", Table: "orders"}}, th), `DROP INDEX CONCURRENTLY "public"."a;b";`},
		{"missing fk index", dbadvisor.BuildMissingFKIndexes([]dbadvisor.FKRow{{Schema: "public", Table: "orders", Columns: []string{"user_id"}}}, th), `CREATE INDEX CONCURRENTLY ON "public"."orders" ("user_id");`},
		{"dead tuples", dbadvisor.BuildBloat(table, th), `VACUUM (ANALYZE) "public"."orders";`},
		{"placeholder is not runnable", dbadvisor.BuildSeqScans(table, th), ""},
		{"ending a session is not offered", dbadvisor.BuildSessions([]dbadvisor.SessionRow{{PID: 7, XactAgeSec: 100}}, th), ""},
	}
	for _, tc := range cases {
		if len(tc.findings) != 1 {
			t.Fatalf("%s: findings = %d", tc.name, len(tc.findings))
		}
		f := tc.findings[0]
		if got := advisorStatement(apiclient.DatabaseAdvisorFinding{Kind: f.Kind, Suggestion: f.Suggestion}); got != tc.want {
			t.Errorf("%s: statement = %q, want %q", tc.name, got, tc.want)
		}
	}
}
