package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun_DatabasesRowsEdit_NeedsYes(t *testing.T) {
	srv, got := newRecordingServer(t, `{"applied":true,"statements":["DELETE FROM t"],"deleted":1}`)
	file := filepath.Join(t.TempDir(), "c.json")
	if err := os.WriteFile(file, []byte(`[{"op":"delete","original":{"id":"1"}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"databases", "rows", "edit", "pg", "public", "t", "--changes", file, "--api-url", srv.URL, "--token", "t"}
	var out, errb bytes.Buffer
	if code := run("levelrail-cli", args, &out, &errb, envMap()); code == exitOK || len(*got) != 0 {
		t.Fatalf("without --yes: exit %d, req=%+v", code, *got)
	}
	runCLIExpectOK(t, append(args, "--dry-run"))
	stdout, _ := runCLIExpectOK(t, append(args, "--yes"))
	if len(*got) != 2 || (*got)[0].path != "/api/v1/databases/pg/tables/public/t/rows/edit" {
		t.Fatalf("req=%+v", *got)
	}
	if strings.Contains((*got)[0].body, "confirm") || !strings.Contains((*got)[1].body, `"confirm":"pg"`) || !strings.Contains(stdout, "1 deleted") {
		t.Errorf("req=%+v out=%q", *got, stdout)
	}
}
