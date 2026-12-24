package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestDatabasesAdvisorRefreshFlag(t *testing.T) {
	var uris []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/databases/") {
			uris = append(uris, r.RequestURI)
		}
		_, _ = w.Write([]byte(`{"engine":"postgres","findings":[]}`))
	}))
	defer srv.Close()
	env := func(string) (string, bool) { return "", false }
	for _, extra := range [][]string{nil, {"--refresh"}} {
		args := append([]string{"main", "--api-url", srv.URL, "--token", "t"}, extra...)
		var stdout, stderr bytes.Buffer
		if code := runDatabasesAdvisor("levelrail-cli", args, &stdout, &stderr, env); code != 0 {
			t.Fatalf("%v: exit %d, stderr %s", extra, code, stderr.String())
		}
	}
	const path = "/api/v1/databases/main/advisor"
	if len(uris) != 2 || uris[0] != path || uris[1] != path+"?refresh=1" {
		t.Fatalf("requests = %v", uris)
	}
}
