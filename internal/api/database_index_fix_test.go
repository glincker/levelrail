package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbaccess"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// indexRuntime answers catalog reads with info and records every other script.
type indexRuntime struct {
	*fakeExecAppRuntime
	mu      sync.Mutex
	info    string
	changes []string
	// hold blocks changes until it is closed; fail is the error a change ends with.
	hold chan struct{}
	fail error
}

func (f *indexRuntime) ExecWithInput(_ context.Context, _ string, _ []string, stdin io.Reader) (io.ReadCloser, error) {
	b, _ := io.ReadAll(stdin)
	script := string(b)
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case strings.Contains(script, "pg_get_indexdef"):
		return io.NopCloser(strings.NewReader(f.info)), nil
	case strings.Contains(script, "k.conkey"):
		return io.NopCloser(strings.NewReader("customer_id\n")), nil
	}
	f.changes = append(f.changes, script)
	if hold := f.hold; hold != nil {
		f.mu.Unlock()
		<-hold
		f.mu.Lock()
	}
	return io.NopCloser(strings.NewReader("")), f.fail
}

func (f *indexRuntime) ran(part string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.ContainsFunc(f.changes, func(s string) bool { return strings.Contains(s, part) })
}

func newIndexFixRouter(t *testing.T) (*Router, *store.DB, *indexRuntime, *http.Cookie) {
	t.Helper()
	db := openTestDB(t)
	fake := &indexRuntime{fakeExecAppRuntime: &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}}}
	rt := NewRouter(discardLogger(), testBrand(), db,
		WithExecRuntime(func(string) (docker.Runtime, error) { return fake, nil }),
		WithDatabaseAccess(db, dbaccess.DefaultTTLLimits()))
	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	return rt, db, fake, loginTestSession(t, rt, db)
}

func waitIndexFix(t *testing.T, db *store.DB, id, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		f, err := db.GetIndexFix(context.Background(), "main", id)
		if err == nil && f.State == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("change %s = %+v %v, want %s", id, f, err, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

const (
	indexFixPath   = "/api/v1/databases/main/index-fixes"
	createIndexFix = `{"action":"create","schema":"public","table":"orders","constraint":"orders_customer_fk"}`
	dropIndexFix   = `{"action":"drop","schema":"public","index":"i"}`
	indexDef       = `"CREATE INDEX i ON public.t USING btree (x)",0,`
)

func TestIndexFixRunsOneAtATimeAndLeavesABuildAlone(t *testing.T) {
	rt, db, fake, cookie := newIndexFixRouter(t)
	fake.hold = make(chan struct{})
	if rec := viewerDo(t, rt, cookie, http.MethodPost, indexFixPath, createIndexFix); rec.Code != http.StatusAccepted {
		t.Fatalf("first = %d %s", rec.Code, rec.Body)
	}
	if rec := viewerDo(t, rt, cookie, http.MethodPost, indexFixPath, createIndexFix); rec.Code != http.StatusConflict {
		t.Fatalf("second = %d %s", rec.Code, rec.Body)
	}
	// The catalog shows the first build as invalid while it runs.
	fake.mu.Lock()
	fake.info = indexDef + "0,0\n"
	fake.mu.Unlock()
	if rec := viewerDo(t, rt, cookie, http.MethodPost, indexFixPath, createIndexFix); rec.Code != http.StatusConflict {
		t.Fatalf("during the build = %d %s", rec.Code, rec.Body)
	}
	close(fake.hold)
	fixes, err := db.ListIndexFixes(context.Background(), "main", 10)
	if err != nil || len(fixes) != 1 {
		t.Fatalf("fixes = %+v %v", fixes, err)
	}
	waitIndexFix(t, db, fixes[0].ID, store.IndexFixSucceeded)
	if fake.ran("DROP INDEX") {
		t.Fatalf("the build in progress was dropped: %v", fake.changes)
	}
}

func TestIndexFixRefusesToDropAUsedIndex(t *testing.T) {
	rt, _, fake, cookie := newIndexFixRouter(t)
	fake.info = indexDef + "1,1\n"
	if rec := viewerDo(t, rt, cookie, http.MethodPost, indexFixPath, dropIndexFix); rec.Code != http.StatusConflict || fake.ran("DROP") {
		t.Fatalf("drop = %d %s", rec.Code, rec.Body)
	}
}

func TestIndexFixUndoRepairsAnInterruptedDrop(t *testing.T) {
	rt, db, fake, cookie := newIndexFixRouter(t)
	// Left at running by a restart, with the index already marked invalid.
	fix := store.IndexFix{ID: "dropped", Database: "main", Schema: "public", Index: "i", Action: indexFixDrop,
		Definition: "CREATE INDEX i ON public.t USING btree (x)", State: store.IndexFixRunning, CreatedAt: time.Now()}
	if err := db.SaveIndexFix(context.Background(), fix); err != nil {
		t.Fatal(err)
	}
	other := fix
	other.ID = "second"
	if err := db.SaveIndexFix(context.Background(), other); !errors.Is(err, store.ErrIndexFixBusy) {
		t.Fatalf("second running change: %v", err)
	}
	fake.info = indexDef + "0,0\n"
	fake.fail = errors.New("connection lost")
	undo := func() {
		t.Helper()
		if rec := viewerDo(t, rt, cookie, http.MethodPost, indexFixPath+"/dropped/undo", ""); rec.Code != http.StatusAccepted {
			t.Fatalf("undo = %d %s", rec.Code, rec.Body)
		}
	}
	undo()
	waitIndexFix(t, db, "dropped", store.IndexFixFailed)
	fake.mu.Lock()
	fake.fail = nil
	fake.mu.Unlock()
	undo()
	waitIndexFix(t, db, "dropped", store.IndexFixUndone)
	if !fake.ran("DROP INDEX CONCURRENTLY") || !fake.ran("CREATE INDEX CONCURRENTLY i") {
		t.Fatalf("changes = %v", fake.changes)
	}
}

func TestUndoFailedCreateKeepsAnIndexItDidNotBuild(t *testing.T) {
	rt, db, fake, cookie := newIndexFixRouter(t)
	fix := store.IndexFix{ID: "failed", Database: "main", Schema: "public", Index: "i", Action: indexFixCreate, State: store.IndexFixFailed, CreatedAt: time.Now()}
	if err := db.SaveIndexFix(context.Background(), fix); err != nil {
		t.Fatal(err)
	}
	fake.info = indexDef + "1,0\n"
	if rec := viewerDo(t, rt, cookie, http.MethodPost, indexFixPath+"/failed/undo", ""); rec.Code != http.StatusConflict || fake.ran("DROP") {
		t.Fatalf("undo = %d %s", rec.Code, rec.Body)
	}
}
