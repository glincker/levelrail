package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestDatabasesImportCSVPreviewsThenApplies(t *testing.T) {
	var sent []apiclient.DatabaseCSVImport
	counted := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/databases/main/tables/public/users/rows/import" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		var in apiclient.DatabaseCSVImport
		_ = json.NewDecoder(r.Body).Decode(&in)
		sent = append(sent, in)
		cols := in.Columns
		if cols == nil {
			cols = map[string]string{"id": "id", "mail": ""}
		}
		n := 1
		out := apiclient.DatabaseCSVImportResult{FileColumns: []string{"id", "mail"}, Columns: cols, Rows: 1}
		if !in.DryRun {
			out.Applied = true
			if counted {
				out.Inserted = &n
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "users.csv")
	if err := os.WriteFile(file, []byte("id,mail\n1,a@example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	do := func(extra ...string) (string, int) {
		sent = nil
		var out, errOut bytes.Buffer
		code := run("levelrail-cli-test", append([]string{"databases", "import-csv", "main", "users", "--in", file, "--api-url", srv.URL}, extra...), &out, &errOut, envMap())
		return out.String(), code
	}

	out, code := do("--dry-run")
	if code != exitOK || !strings.Contains(out, "mail -> (skipped)") || len(sent) != 1 || !sent[0].DryRun {
		t.Fatalf("dry run = %d %q, sent = %+v", code, out, sent)
	}
	out, code = do("--map", "mail=email", "--yes")
	if code != exitOK || !strings.Contains(out, "added 1 rows to public.users") {
		t.Fatalf("apply = %d %q", code, out)
	}
	last := sent[len(sent)-1]
	if len(sent) != 3 || !sent[1].DryRun || last.DryRun || last.Confirm != "main" || last.Columns["mail"] != "email" || last.Columns["id"] != "id" {
		t.Fatalf("sent = %+v", sent)
	}
	counted = false
	if out, code = do("--yes"); code != exitOK || !strings.Contains(out, "number of added rows is unknown") || strings.Contains(out, "added 1 rows") {
		t.Fatalf("uncounted = %d %q", code, out)
	}
}
