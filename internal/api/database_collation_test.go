package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/dbcollation"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// collationRuntime is a server with one index built by an older library.
type collationRuntime struct {
	docker.Runtime
	mu       sync.Mutex
	recorded string
	oid      int
	freeKB   string
	// gate holds a rebuild until the test lets it go.
	gate chan struct{}
}

func (f *collationRuntime) InspectByName(context.Context, string) (*docker.ContainerState, error) {
	return &docker.ContainerState{ID: "c1", Running: true}, nil
}

func (f *collationRuntime) ExecWithInput(_ context.Context, _ string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	in, _ := io.ReadAll(stdin)
	script, out := string(in), ""
	if strings.Contains(script, "REINDEX INDEX") {
		<-f.gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case cmd[0] == "printenv":
		out = "main"
	case cmd[0] == "sh":
		out = f.freeKB
	case strings.Contains(script, "'databases', ("):
		out = `{"major":17,"databases":[{"name":"main","connect":true}]}`
	case strings.Contains(script, "'partitions', "):
		out = fmt.Sprintf(`{"recorded":%q,"actual":"2.41","libc":"2.41","sorted":true,"indexes":[{"oid":%d,"file":1,"table_oid":9,"schema":"public","table":"users","index":"users_email_key","bytes":1000,"default":true}]}`, f.recorded, f.oid)
	case strings.Contains(script, "WHERE i.indrelid = "):
		out = fmt.Sprintf(`[{"oid":%d,"file":1,"name":"users_email_key","usable":true}]`, f.oid)
	case strings.Contains(script, "REINDEX INDEX"):
		f.oid++
	case strings.Contains(script, "REFRESH COLLATION VERSION"):
		f.recorded = "2.41"
	}
	return io.NopCloser(strings.NewReader(out)), nil
}

func TestDatabaseCollationRebuild(t *testing.T) {
	rt, db, _ := newViewerTestRouter(t, store.EnginePostgres)
	live := &collationRuntime{recorded: "2.36", oid: 1, freeKB: "99999999", gate: make(chan struct{})}
	rt.execRuntime = func(string) (docker.Runtime, error) { return live, nil }
	cookie := loginTestSession(t, rt, db)
	const base = "/api/v1/databases/main/collation"

	rec := viewerDo(t, rt, cookie, http.MethodGet, base, "")
	var plan collationResource
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("check = %d %s", rec.Code, rec.Body)
	}
	if plan.State != "changed" || plan.Indexes != 1 || !plan.CanRebuild || !plan.MayAct || plan.Databases[0].Recorded != "2.36" || plan.Databases[0].Actual != "2.41" {
		t.Fatalf("plan = %+v", plan)
	}

	body := func(hash, confirm string) string {
		b, _ := json.Marshal(collationRebuildRequest{PlanHash: hash, Confirm: confirm})
		return string(b)
	}
	refuse := func(name, body string, want int) {
		t.Helper()
		if rec := viewerDo(t, rt, cookie, http.MethodPost, base+"/rebuild", body); rec.Code != want {
			t.Fatalf("%s = %d %s, want %d", name, rec.Code, rec.Body, want)
		}
	}
	refuse("no confirm", body(plan.PlanHash, ""), http.StatusBadRequest)
	refuse("other plan", body("old", "main"), http.StatusConflict)
	unmark, free := backup.TryMarkImport(backup.DatabaseBusyKey("main"))
	if !free {
		t.Fatal("the database is already held")
	}
	refuse("busy database", body(plan.PlanHash, "main"), http.StatusConflict)
	unmark()
	live.freeKB = "1"
	refuse("full disk", body(plan.PlanHash, "main"), http.StatusInsufficientStorage)
	live.freeKB = "99999999"

	refuse("start", body(plan.PlanHash, "main"), http.StatusAccepted)
	refuse("second start", body(plan.PlanHash, "main"), http.StatusConflict)
	if rec := viewerDo(t, rt, cookie, http.MethodPut, "/api/v1/databases/main/version", `{"version":"16.4"}`); rec.Code != http.StatusConflict {
		t.Fatalf("version change during a rebuild = %d %s", rec.Code, rec.Body)
	}
	close(live.gate)

	desired, err := db.GetDesiredDatabase(t.Context(), "main")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	run := rt.collation.run(desired)
	for run.Status == store.BackupStatusRunning && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		run = rt.collation.run(desired)
	}
	if run.Status != store.BackupStatusSucceeded || run.Done != 1 || len(run.Accepted) != 1 {
		t.Fatalf("run = %+v", run)
	}
	rec = viewerDo(t, rt, cookie, http.MethodGet, base, "")
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || plan.State != "ok" || plan.Indexes != 0 {
		t.Fatalf("after the rebuild = %s", rec.Body)
	}
	trail, err := db.ListAuditEntries(t.Context(), 50, nil, store.AuditEntryFilter{Action: AuditActionCollationRebuild})
	if err != nil || len(trail) != 2 {
		t.Fatalf("audit = %+v, %v", trail, err)
	}
}

func TestCollationPassGivesEveryDatabaseATurn(t *testing.T) {
	rt, _, _ := newViewerTestRouter(t, store.EnginePostgres)
	live := &collationRuntime{recorded: "2.36", oid: 1, freeKB: "99999999"}
	rt.execRuntime = func(string) (docker.Runtime, error) { return live, nil }
	set := rt.unsavedSettings().DBCollation(t.Context())
	set.PerPass = 1
	dbs := []store.DesiredDatabase{{Name: "a", Engine: store.EnginePostgres, Version: "17"}, {Name: "b", Engine: store.EnginePostgres, Version: "17"}}
	rt.collationPassWith(t.Context(), dbs, set)
	rt.collationPassWith(t.Context(), dbs, set)
	for _, d := range dbs {
		if _, ok := rt.collation.check(d); !ok {
			t.Fatalf("%s was never read", d.Name)
		}
	}
	if rt.collation.due(dbs[0], "c1", set.CheckEvery) {
		t.Fatal("a fresh result of the same container is read again")
	}
	if !rt.collation.due(dbs[0], "c2", set.CheckEvery) {
		t.Fatal("a new container with the same version is not read")
	}
	if _, ok := rt.collation.check(dbs[0]); ok {
		t.Fatal("the result of the old container is still shown")
	}
}

func TestCollationRefusesDamagingPatchVersion(t *testing.T) {
	for patch, want := range map[int]string{3: "patch_first", 4: "nothing_to_do"} {
		if code, _ := collationRefusal(dbcollation.Report{Major: 14, Patch: patch}, collationResource{}); code != want {
			t.Errorf("14.%d = %q, want %q", patch, code, want)
		}
	}
}
