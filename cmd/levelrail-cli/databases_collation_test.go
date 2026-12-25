package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestDatabasesCollationFix(t *testing.T) {
	var sent []apiclient.CollationRebuildRequest
	status := "succeeded"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/databases/main/collation":
			_, _ = w.Write([]byte(`{"summary":"rebuild 1","indexes":1,"can_rebuild":true,"plan_hash":"h1","databases":[{"name":"main","state":"changed","recorded":"2.36","actual":"2.41","indexes":1}]}`))
		case "/api/v1/databases/main/collation/run":
			_, _ = w.Write([]byte(`{"run":{"id":"r1","status":"` + status + `","summary":"1 of 1 indexes rebuilt"}}`))
		default:
			var in apiclient.CollationRebuildRequest
			_ = json.NewDecoder(r.Body).Decode(&in)
			sent = append(sent, in)
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"id":"r1","status":"running"}`))
		}
	}))
	defer srv.Close()
	do := func(extra ...string) (string, int) {
		sent = nil
		var out, errOut bytes.Buffer
		code := run("levelrail-cli-test", append([]string{"databases", "collation", "fix", "main", "--api-url", srv.URL}, extra...), &out, &errOut, envMap())
		return out.String(), code
	}
	if out, code := do("--dry-run"); code != exitOK || len(sent) != 0 || !strings.Contains(out, "2.36") || !strings.Contains(out, "2.41") {
		t.Fatalf("dry run = %d %q, sent %+v", code, out, sent)
	}
	if _, code := do("--confirm", "other"); code == exitOK || len(sent) != 0 {
		t.Fatalf("wrong name = %d, sent %+v", code, sent)
	}
	if out, code := do("--confirm", "main", "--wait"); code != exitOK || len(sent) != 1 || sent[0].PlanHash != "h1" || !strings.Contains(out, "1 of 1") {
		t.Fatalf("fix = %d %q, sent %+v", code, out, sent)
	}
	status = "incomplete"
	if _, code := do("--confirm", "main", "--wait"); code != exitDeployFailed {
		t.Fatalf("a run with problems ended with %d", code)
	}
}
