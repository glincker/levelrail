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

func TestBackupsRestoreTable(t *testing.T) {
	var sent []apiclient.TableRestoreRequest
	runs := `[{"id":"tbr_old","status":"succeeded","rows":99},{"id":"tbr_1","schema":"public","table":"orders","new_table":"orders_copy","status":"succeeded","rows":12}]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/databases/main/table-restores" {
			_, _ = w.Write([]byte(runs))
			return
		}
		var in apiclient.TableRestoreRequest
		_ = json.NewDecoder(r.Body).Decode(&in)
		sent = append(sent, in)
		if in.DryRun {
			_, _ = w.Write([]byte(`{"backup_id":"bkh_1","schema":"public","table":"orders","new_table":"orders_copy","table_exists":true,"plan_hash":"h1","not_copied":["foreign keys"]}`))
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"id":"tbr_1","status":"running"}`))
	}))
	defer srv.Close()
	do := func(extra ...string) (string, string, int) {
		sent = nil
		var out, errOut bytes.Buffer
		code := run("levelrail-cli-test", append([]string{"backups", "restore-table", "main", "orders", "--backup", "bkh_1", "--api-url", srv.URL}, extra...), &out, &errOut, envMap())
		return out.String(), errOut.String(), code
	}

	out, _, code := do("--dry-run")
	if code != exitOK || !strings.Contains(out, "not copied: foreign keys") || len(sent) != 1 || !sent[0].DryRun {
		t.Fatalf("dry run = %d %q, sent = %+v", code, out, sent)
	}
	if _, _, code = do("--confirm", "other"); code == exitOK || len(sent) != 1 {
		t.Fatalf("wrong name = %d, sent = %+v", code, sent)
	}
	out, _, code = do("--confirm", "main", "--wait")
	if code != exitOK || !strings.Contains(out, "12 rows") || strings.Contains(out, "99") {
		t.Fatalf("run = %d %q", code, out)
	}
	if last := sent[len(sent)-1]; len(sent) != 2 || last.DryRun || last.PlanHash != "h1" || last.NewTable != "orders_copy" || last.Confirm != "main" {
		t.Fatalf("sent = %+v", sent)
	}
	runs = `[]`
	if _, errOut, code := do("--confirm", "main", "--wait"); code == exitOK || !strings.Contains(errOut, "server restarted") {
		t.Fatalf("lost run = %d %q", code, errOut)
	}
}
