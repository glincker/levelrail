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

func TestImportUndoKeepsRecordUntilRemoved(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var items []apiclient.PlatformImportUndoItem
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
	}))
	t.Cleanup(srv.Close)
	saveImportUndo("cli", srv.URL, []apiclient.PlatformImportRecord{{Kind: "a", Name: "one", ID: "1"}, {Kind: "a", Name: "two", ID: "2"}}, &bytes.Buffer{})
	path, err := importUndoPath("cli")
	if err != nil {
		t.Fatal(err)
	}
	env := importEnv(map[string]string{"APP_API_TOKEN": "cp-token"})
	undo := func(url string) int {
		var out, errb bytes.Buffer
		return runImportPlatformUndo("cli", []string{"--yes", "--api-url", url}, strings.NewReader(""), &out, &errb, env)
	}

	if code := undo("http://127.0.0.1:1"); code == exitOK || calls != 0 {
		t.Fatalf("other server: exit %d, calls %d", code, calls)
	}
	items = []apiclient.PlatformImportUndoItem{{Kind: "a", Name: "one", ID: "1", Action: "removed"}, {Kind: "a", Name: "two", ID: "2", Action: "skipped"}}
	if code := undo(srv.URL); code != exitCheckFailed {
		t.Fatalf("skipped item: exit %d", code)
	}
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	rec, err := parseImportUndo(data)
	if err != nil || rec.APIURL != srv.URL || len(rec.Records) != 1 || rec.Records[0].Name != "two" {
		t.Fatalf("kept record = %+v %v", rec, err)
	}
	items = []apiclient.PlatformImportUndoItem{{Kind: "a", Name: "two", ID: "2", Action: "removed"}}
	if code := undo(srv.URL); code != exitOK {
		t.Fatalf("all removed: exit %d", code)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("record should be gone: %v", err)
	}
}
