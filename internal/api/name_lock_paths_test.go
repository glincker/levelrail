package api

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/dbprovision"
	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// waitsForName runs fn while name is locked and fails when fn finishes before the lock is released.
func waitsForName(t *testing.T, name string, fn func()) {
	t.Helper()
	unlock := lockAppName(name)
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
		t.Errorf("finished while %q was locked", name)
	case <-time.After(300 * time.Millisecond):
	}
	unlock()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatalf("still blocked after %q was released", name)
	}
}

func newNameLockRouter(t *testing.T) (*Router, *store.DB, *secrets.Manager) {
	t.Helper()
	db := openTestDB(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	mgr := secrets.NewManager(db, mk)
	return NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithSecretSetter(mgr)), db, mgr
}

func setStoredKey(t *testing.T, mgr *secrets.Manager, name string) {
	t.Helper()
	if err := mgr.SetValue(context.Background(), name, "KEY", "v"); err != nil {
		t.Fatal(err)
	}
}

func wantStoredKey(t *testing.T, mgr *secrets.Manager, name string, want bool) {
	t.Helper()
	_, err := mgr.Resolve(context.Background(), name, "KEY")
	if err != nil && !errors.Is(err, secrets.ErrValueNotFound) {
		t.Fatal(err)
	}
	if got := err == nil; got != want {
		t.Errorf("stored value of %q present = %v, want %v", name, got, want)
	}
}

func TestNameLock_DatabaseCopiesWaitForNewName(t *testing.T) {
	ctx := context.Background()
	const branches = "/api/v1/databases/main/branches"
	const pitr = "/api/v1/databases/main/pitr-restore"
	saveMain := func(t *testing.T, db *store.DB, engine, version string) {
		t.Helper()
		res := &store.ServiceResources{MemoryBytes: 512 << 20}
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: engine, Version: version, Resources: res}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name, path, newName, body string
		setup                     func(t *testing.T) (*Router, *store.DB, *http.Cookie)
	}{
		{"clone restore", "/api/v1/databases/main/restore-as-new", "main-staging", `{"backup_id":"bkh_1","new_name":"main-staging"}`, func(t *testing.T) (*Router, *store.DB, *http.Cookie) {
			rt, db := newTestRouterWithCloneRestoreRunner(t, newFakeCloneRestoreRunner())
			saveMain(t, db, store.EnginePostgres, "16")
			seedSucceededBackupForCloneRestore(t, db, "main")
			return rt, db, loginTestSession(t, rt, db)
		}},
		{"backup branch", branches, "main-try", `{"name":"main-try","backup_id":"bkh_1"}`, func(t *testing.T) (*Router, *store.DB, *http.Cookie) {
			rt, db, _ := newBranchRouter(t, nil)
			saveMain(t, db, store.EnginePostgres, "16")
			seedSucceededBackupForCloneRestore(t, db, "main")
			return rt, db, loginTestSession(t, rt, db)
		}},
		{"live branch", branches, "main-try", `{"name":"main-try","mode":"data","ttl":"7d"}`, func(t *testing.T) (*Router, *store.DB, *http.Cookie) {
			rt, db, cookie, _ := newLiveBranchRouter(t)
			return rt, db, cookie
		}},
		{"branch reset", branches + "/b1/reset", "b1", `{"confirm":"b1"}`, func(t *testing.T) (*Router, *store.DB, *http.Cookie) {
			rt, db, cookie, _ := newLiveBranchRouter(t)
			branchDo(t, rt, cookie, http.MethodPost, branches, `{"name":"b1"}`)
			row, err := db.GetDatabaseBranch(ctx, "b1")
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC().Format(time.RFC3339)
			for _, p := range [][2]string{{"requested", "cloning"}, {"cloning", "credentials"}, {"credentials", "verifying"}, {"verifying", "ready"}} {
				if err := db.UpdateDatabaseBranchState(ctx, row.ID, p[0], p[1], "", now); err != nil {
					t.Fatal(err)
				}
			}
			return rt, db, cookie
		}},
		{"postgres point in time copy", pitr, "main-copy", `{"base_backup_id":"b1","target_time":"2026-01-01T00:00:00Z","restore_as":"main-copy"}`, func(t *testing.T) (*Router, *store.DB, *http.Cookie) {
			rt, db := newTestRouterWithPITR(t, nil, &fakePITRCloneRunner{newFakePITRRestoreRunner(), make(chan [2]string, 1)})
			seedPostgresDatabaseForAPI(t, db)
			if err := db.SetDatabasePITR(ctx, "main", true, "2026-01-01T00:00:00Z"); err != nil {
				t.Fatal(err)
			}
			seedBaseBackup(t, db, "bkt_x", "main", "b1", "2026-01-01T00:00:00Z")
			return rt, db, loginTestSession(t, rt, db)
		}},
		{"mariadb point in time copy", pitr, "main-copy", `{"base_backup_id":"bbh_1","target_time":"2026-08-14T03:00:00Z","restore_as":"main-copy"}`, func(t *testing.T) (*Router, *store.DB, *http.Cookie) {
			rt, db := newMySQLPITRRouter(t, newFakeMySQLPITRRunner())
			seedPITRDatabase(t, db, store.EngineMariaDB, true)
			return rt, db, loginTestSession(t, rt, db)
		}},
		{"mongodb point in time copy", pitr, "main-copy", `{"base_backup_id":"bbh_1","target_time":"2026-08-14T03:00:00Z","restore_as":"main-copy"}`, func(t *testing.T) (*Router, *store.DB, *http.Cookie) {
			db := openTestDB(t)
			rt := NewRouter(discardLogger(), testBrand(), db, WithMongoPITRRestoreRunner(&fakeMongoPITRRunner{calls: make(chan backup.MongoPITRRestore, 1)}))
			saveMain(t, db, store.EngineMongoDB, "7")
			return rt, db, loginTestSession(t, rt, db)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			rt, db, cookie := c.setup(t)
			req := authedRequest(t, cookie, http.MethodPost, c.path, c.body)
			waitsForName(t, c.newName, func() {
				if rec := serve(rt, req); rec.Code != http.StatusAccepted {
					t.Errorf("status = %d: %s", rec.Code, rec.Body)
				}
			})
			if _, err := db.GetDesiredDatabase(ctx, c.newName); err != nil {
				t.Errorf("new database: %v", err)
			}
		})
	}
}

// The restore to a node picks a random database name, so no test can hold that lock; check the call order instead.
func TestNameLock_RestoreToNodeLocksBeforeCreate(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "app_restore_to_node.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	creates := 0
	for _, decl := range f.Decls {
		var lock token.Pos
		ast.Inspect(decl, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "lockAppName" {
				lock = call.Pos()
			}
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "createDesiredDatabase" {
				creates++
				if !lock.IsValid() {
					t.Error("createDesiredDatabase is called before lockAppName")
				}
			}
			return true
		})
	}
	if creates == 0 {
		t.Fatal("no createDesiredDatabase call found")
	}
}

func TestRollbackAppImportItem_OnlyRemovesItsOwnApp(t *testing.T) {
	ctx := context.Background()
	rt, db, mgr := newNameLockRouter(t)
	for name, session := range map[string]string{"imported": "sess", "other": "sess-2"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "i:1", Port: 80, Labels: map[string]string{platformimport.LabelSession: session}}); err != nil {
			t.Fatal(err)
		}
		setStoredKey(t, mgr, name)
	}

	rt.rollbackAppImportItem(ctx, "sess", store.AppImportItem{TargetName: "imported"})
	if _, err := db.GetDesiredService(ctx, "imported"); !errors.Is(err, store.ErrServiceNotFound) {
		t.Errorf("imported app: err = %v, want not found", err)
	}
	wantStoredKey(t, mgr, "imported", false)

	rt.rollbackAppImportItem(ctx, "sess", store.AppImportItem{TargetName: "other"})
	if _, err := db.GetDesiredService(ctx, "other"); err != nil {
		t.Errorf("app of another import: %v", err)
	}
	wantStoredKey(t, mgr, "other", true)

	// A name with no app left may already be in use by a create that has only stored its secrets.
	setStoredKey(t, mgr, "gone")
	if got := rt.rollbackAppImportItem(ctx, "sess", store.AppImportItem{TargetName: "gone"}); got != "the app was already gone" {
		t.Errorf("missing app: %q", got)
	}
	wantStoredKey(t, mgr, "gone", true)
}

func TestRollbackClone_LeavesAppOfAnotherGroup(t *testing.T) {
	ctx := context.Background()
	rt, db, mgr := newNameLockRouter(t)
	seedAppGroup(t, db, "stack", "")
	for name, appID := range map[string]string{"copy": "", "taken": "stack"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, AppID: appID, Image: "i:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
		setStoredKey(t, mgr, name)
	}

	target := func(name string) string {
		t.Helper()
		made, err := rt.cloneTarget(ctx, name)
		if err != nil || made == "" {
			t.Fatalf("target of %q = %q, %v", name, made, err)
		}
		return made
	}
	rt.rollbackCloneOf(ctx, "copy", "", "")
	wantStoredKey(t, mgr, "copy", true)

	made := target("copy")
	rt.rollbackCloneOf(ctx, "copy", "", made)
	if _, err := db.GetDesiredService(ctx, "copy"); !errors.Is(err, store.ErrServiceNotFound) {
		t.Errorf("clone: err = %v, want not found", err)
	}
	wantStoredKey(t, mgr, "copy", false)

	// The same name in the same group again is a different app.
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "copy", Image: "i:2", Port: 80}); err != nil {
		t.Fatal(err)
	}
	setStoredKey(t, mgr, "copy")
	rt.rollbackCloneOf(ctx, "copy", "", made)
	if _, err := db.GetDesiredService(ctx, "copy"); err != nil {
		t.Errorf("app created again: %v", err)
	}
	wantStoredKey(t, mgr, "copy", true)

	rt.rollbackCloneOf(ctx, "taken", "", target("taken"))
	if _, err := db.GetDesiredService(ctx, "taken"); err != nil {
		t.Errorf("app of another group: %v", err)
	}
	wantStoredKey(t, mgr, "taken", true)

	setStoredKey(t, mgr, "gone")
	rt.rollbackClone(ctx, "gone")
	wantStoredKey(t, mgr, "gone", true)
}

func TestNameLock_CascadeDeletesDatabaseAndCredentials(t *testing.T) {
	ctx := context.Background()
	rt, db, mgr := newNameLockRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedCascade(t, db)
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateDatabaseProject(ctx, "main", "proj_1"); err != nil {
		t.Fatal(err)
	}
	setStoredKey(t, mgr, "main")

	stale := store.DesiredDatabase{Name: "main", InstanceID: "an-older-database"}
	if err := rt.cascadeDeleteDatabase(ctx, stale, nil); err == nil {
		t.Error("a replaced database was deleted")
	}
	wantStoredKey(t, mgr, "main", true)

	req := authedRequest(t, cookie, http.MethodDelete, "/api/v1/projects/proj_1?cascade=true", "")
	waitsForName(t, "main", func() {
		if rec := serve(rt, req); rec.Code != http.StatusOK {
			t.Errorf("status = %d: %s", rec.Code, rec.Body)
		}
	})
	if _, err := db.GetDesiredDatabase(ctx, "main"); !errors.Is(err, store.ErrDatabaseNotFound) {
		t.Errorf("database: err = %v, want not found", err)
	}
	wantStoredKey(t, mgr, "main", false)
}

func TestNameLock_DiscardPendingErasesCredentials(t *testing.T) {
	ctx := context.Background()
	rt, db, mgr := newNameLockRouter(t)
	cookie := loginTestSession(t, rt, db)
	mustCreateDatabase(t, rt, cookie, `{"name":"main","engine":"redis","version":"7"}`)
	dbprovision.NewRecorder(db).Open(ctx, "main").Fail(dbprovision.StepCreateVolume, errors.New("pull failed"))
	setStoredKey(t, mgr, "main")

	req := authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/provision/discard", `{"confirm":true}`)
	waitsForName(t, "main", func() {
		if rec := serve(rt, req); rec.Code != http.StatusNoContent {
			t.Errorf("status = %d: %s", rec.Code, rec.Body)
		}
	})
	wantStoredKey(t, mgr, "main", false)
}

func TestNameLock_MigrationHubTarget(t *testing.T) {
	ctx := context.Background()
	rt, db, mgr := newNameLockRouter(t)
	sess := store.MigrationSession{ID: "s1", Engine: store.EnginePostgres, CreatedAt: time.Now()}
	items := []store.MigrationItem{
		{SessionID: "s1", SourceDB: "a", TargetName: "moved", TargetVersion: "16", Selected: true},
		{SessionID: "s1", SourceDB: "b", TargetName: "web", TargetVersion: "16", Selected: true},
	}
	if err := db.CreateMigrationSession(ctx, sess, items); err != nil {
		t.Fatal(err)
	}
	seedApp(t, db, "web")
	setStoredKey(t, mgr, "web")
	setStoredKey(t, mgr, "moved")

	waitsForName(t, "moved", func() {
		if err := rt.hubEnsureTarget(ctx, sess, &items[0]); err != nil {
			t.Errorf("create target: %v", err)
		}
	})
	if _, err := db.GetDesiredDatabase(ctx, "moved"); err != nil {
		t.Errorf("target: %v", err)
	}
	wantStoredKey(t, mgr, "moved", false)

	if err := rt.hubEnsureTarget(ctx, sess, &items[1]); err == nil {
		t.Error("a name held by an app was accepted")
	}
	wantStoredKey(t, mgr, "web", true)
}
