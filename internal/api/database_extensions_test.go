package api

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const extensionsCSV = "pg_trgm,1.6,,false,trigram\nvector,0.8.0,0.8.0,true,vector type\n"

// failingRuntime fails the exec whose script matches fail, with the engine's own error text.
type failingRuntime struct {
	*scriptedRuntime
	fail, stderr string
}

func (f *failingRuntime) ExecWithInput(ctx context.Context, id string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	b, _ := io.ReadAll(stdin)
	if strings.Contains(string(b), f.fail) {
		return nil, &docker.ExecExitError{ExitCode: 3, Stderr: f.stderr}
	}
	return f.scriptedRuntime.ExecWithInput(ctx, id, cmd, strings.NewReader(string(b)))
}

func TestDatabaseExtensions_ListEnableDisable(t *testing.T) {
	rt, db, fake := newAccessTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	fake.outs = []string{extensionsCSV}
	rec := viewerDo(t, rt, cookie, http.MethodGet, "/api/v1/databases/main/extensions", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"installed_version":"0.8.0"`) {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}

	fake.outs = []string{extensionsCSV, ""}
	if rec := viewerDo(t, rt, cookie, http.MethodPut, "/api/v1/databases/main/extensions/pg_trgm", ""); rec.Code != http.StatusOK {
		t.Fatalf("enable = %d %s", rec.Code, rec.Body.String())
	}
	if last := fake.scripts[len(fake.scripts)-1]; last != "CREATE EXTENSION IF NOT EXISTS \"pg_trgm\";\n" {
		t.Errorf("enable script = %q", last)
	}
	fake.outs = []string{extensionsCSV}
	if rec := viewerDo(t, rt, cookie, http.MethodPut, "/api/v1/databases/main/extensions/evil%22%3Bx", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("bad name = %d", rec.Code)
	}
	fake.outs = []string{extensionsCSV}
	if rec := viewerDo(t, rt, cookie, http.MethodPut, "/api/v1/databases/main/extensions/postgis", ""); rec.Code != http.StatusNotFound {
		t.Errorf("unavailable = %d", rec.Code)
	}

	fake.outs = []string{extensionsCSV, ""}
	if rec := viewerDo(t, rt, cookie, http.MethodDelete, "/api/v1/databases/main/extensions/vector", ""); rec.Code != http.StatusOK {
		t.Fatalf("disable = %d %s", rec.Code, rec.Body.String())
	}
	if last := fake.scripts[len(fake.scripts)-1]; strings.Contains(last, "CASCADE") {
		t.Errorf("default disable cascaded: %q", last)
	}
	fake.outs = []string{extensionsCSV}
	if rec := viewerDo(t, rt, cookie, http.MethodDelete, "/api/v1/databases/main/extensions/pg_trgm", ""); rec.Code != http.StatusConflict {
		t.Errorf("not installed = %d", rec.Code)
	}

	entries, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.Action] = true
	}
	if !seen[AuditActionDatabaseExtensionEnable] || !seen[AuditActionDatabaseExtensionDisable] {
		t.Errorf("audit actions = %v", seen)
	}
}

func TestDatabaseExtensions_DependencyErrorAndEngine(t *testing.T) {
	rt, db, fake := newAccessTestRouter(t)
	rt.execRuntime = func(string) (docker.Runtime, error) {
		return &failingRuntime{scriptedRuntime: fake, fail: "DROP EXTENSION", stderr: "psql:x:1: ERROR:  cannot drop extension vector because other objects depend on it\nDETAIL: column embedding depends on type vector"}, nil
	}
	cookie := loginTestSession(t, rt, db)
	fake.outs = []string{extensionsCSV}
	rec := viewerDo(t, rt, cookie, http.MethodDelete, "/api/v1/databases/main/extensions/vector", "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "other objects depend on it") {
		t.Fatalf("dependency error = %d %s", rec.Code, rec.Body.String())
	}

	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "cache", Engine: store.EngineRedis, Version: "7"}); err != nil {
		t.Fatal(err)
	}
	if rec := viewerDo(t, rt, cookie, http.MethodGet, "/api/v1/databases/cache/extensions", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("non-postgres = %d", rec.Code)
	}
}
