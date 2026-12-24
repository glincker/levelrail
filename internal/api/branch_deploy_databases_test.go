package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const branchTestDatabase = "web-br-dev-db-preview"

func setUpBranchDatabaseApp(t *testing.T) (*Router, *store.DB, string, *fakePreviewDBRuntime) {
	t.Helper()
	rt, db, secret, _ := setUpPreviewApp(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: "postgres", Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceDatabaseAttachment(ctx, "web", &store.DatabaseAttachment{DatabaseName: "main", EnvVar: "DATABASE_URL", Field: "url"}); err != nil {
		t.Fatal(err)
	}
	runtime := newFakePreviewDBRuntime()
	rt.execRuntime = func(string) (docker.Runtime, error) { return runtime, nil }
	return rt, db, secret, runtime
}

func pushOK(t *testing.T, rt *Router, secret, sha string) {
	t.Helper()
	if rec := sendBranchPush(rt, secret, "refs/heads/dev", sha); rec.Code != http.StatusOK {
		t.Fatalf("push %s: status = %d, body = %s", sha, rec.Code, rec.Body.String())
	}
}

func databaseGone(t *testing.T, db *store.DB, name string) bool {
	t.Helper()
	_, err := db.GetDesiredDatabase(context.Background(), name)
	if err != nil && !errors.Is(err, store.ErrDatabaseNotFound) {
		t.Fatal(err)
	}
	return err != nil
}

func TestBranchDatabase_OffByDefault(t *testing.T) {
	rt, db, secret, _ := setUpBranchDatabaseApp(t)
	setBranchDeployPolicy(t, rt, db, `{"mode":"all"}`)
	pushOK(t, rt, secret, "sha1")
	if !databaseGone(t, db, branchTestDatabase) {
		t.Fatal("no database may be created unless the setting is on")
	}
}

func TestBranchDatabase_KeptAcrossPushesAndRemovedWithBranch(t *testing.T) {
	rt, db, secret, _ := setUpBranchDatabaseApp(t)
	ctx := context.Background()
	setBranchDeployPolicy(t, rt, db, `{"mode":"all","database_strategy":"fresh"}`)
	pushOK(t, rt, secret, "sha1")
	first, err := db.GetDesiredDatabase(ctx, branchTestDatabase)
	if err != nil {
		t.Fatalf("branch database missing: %v", err)
	}
	svc, err := db.GetDesiredService(ctx, "web-br-dev")
	if err != nil || svc.DatabaseAttachment == nil || svc.DatabaseAttachment.DatabaseName != branchTestDatabase {
		t.Fatalf("branch app must use its own database: %+v err=%v", svc, err)
	}

	// Turning the setting off keeps an existing branch database and its data.
	setBranchDeployPolicy(t, rt, db, `{"mode":"all","database_strategy":"none"}`)
	pushOK(t, rt, secret, "sha2")
	second, err := db.GetDesiredDatabase(ctx, branchTestDatabase)
	if err != nil || second.InstanceID != first.InstanceID {
		t.Fatalf("a push must keep the same database: err=%v", err)
	}

	pushOK(t, rt, secret, zeroSHA)
	if !databaseGone(t, db, branchTestDatabase) {
		t.Fatal("deleting the branch must remove its database")
	}
	if databaseGone(t, db, "main") {
		t.Fatal("the production database must never be removed")
	}
}

func TestBranchDatabase_NeverAdoptsOrDeletesAnotherDatabase(t *testing.T) {
	rt, db, secret, _ := setUpBranchDatabaseApp(t)
	ctx := context.Background()
	mine := store.DesiredDatabase{Name: branchTestDatabase, Engine: "postgres", Version: "15"}
	if err := db.SaveDesiredDatabase(ctx, mine); err != nil {
		t.Fatal(err)
	}
	setBranchDeployPolicy(t, rt, db, `{"mode":"all","database_strategy":"fresh"}`)
	pushOK(t, rt, secret, "sha1")
	if svc, _ := db.GetDesiredService(ctx, "web-br-dev"); svc == nil || svc.DatabaseAttachment != nil {
		t.Fatalf("a database this feature did not create must not be attached: %+v", svc)
	}
	pushOK(t, rt, secret, zeroSHA)
	if databaseGone(t, db, branchTestDatabase) {
		t.Fatal("cleanup removed a database it did not create")
	}

	// The same name reused after the branch database was deleted by hand.
	if err := db.DeleteDesiredDatabase(ctx, branchTestDatabase); err != nil {
		t.Fatal(err)
	}
	pushOK(t, rt, secret, "sha2")
	if err := db.DeleteDesiredDatabase(ctx, branchTestDatabase); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredDatabase(ctx, mine); err != nil {
		t.Fatal(err)
	}
	pushOK(t, rt, secret, zeroSHA)
	if databaseGone(t, db, branchTestDatabase) {
		t.Fatal("cleanup removed a later database that reused the name")
	}
}

func TestBranchDatabase_FailedRemovalIsRetriedBySweep(t *testing.T) {
	rt, db, secret, runtime := setUpBranchDatabaseApp(t)
	ctx := context.Background()
	setBranchDeployPolicy(t, rt, db, `{"mode":"all","database_strategy":"fresh"}`)
	pushOK(t, rt, secret, "sha1")
	runtime.containers[databaseContainerName(branchTestDatabase)] = &docker.ContainerState{ID: "c1", Name: databaseContainerName(branchTestDatabase), Running: true}
	runtime.removeErr = errors.New("docker is busy")
	if rec := sendBranchPush(rt, secret, "refs/heads/dev", zeroSHA); rec.Code != http.StatusMultiStatus {
		t.Fatalf("status = %d, want 207, body = %s", rec.Code, rec.Body.String())
	}
	runtime.removeErr = nil
	if swept, err := rt.SweepStaleBranchDeploys(ctx); err != nil || swept != 1 {
		t.Fatalf("swept=%d err=%v, want 1 nil", swept, err)
	}
	if !databaseGone(t, db, branchTestDatabase) {
		t.Fatal("the sweep must finish the removal")
	}
}

func TestBranchDatabase_SeedCopiesOnceAndOnlyWhenChosen(t *testing.T) {
	rt, db, secret, _ := setUpBranchDatabaseApp(t)
	runner := newFakeCloneRestoreRunner()
	rt.cloneRestoreRunner = runner
	seedSucceededBackupForCloneRestore(t, db, "main")
	setBranchDeployPolicy(t, rt, db, `{"mode":"all","database_strategy":"seed"}`)
	pushOK(t, rt, secret, "sha1")
	if c := runner.awaitCall(t); c.sourceDatabaseName != "main" || c.newDatabaseName != branchTestDatabase {
		t.Fatalf("restore = %+v, want main into %s", c, branchTestDatabase)
	}
	pushOK(t, rt, secret, "sha2")
	row, err := db.GetBranchDeployBySlug(context.Background(), "web", "dev")
	if err != nil || !strings.Contains(row.StatusReason, "kept the branch database") {
		t.Fatalf("second push must keep the seeded data: row=%+v err=%v", row, err)
	}
	if len(runner.calls) != 0 {
		t.Fatal("a later push must not overwrite branch data with a backup")
	}
}

func TestBranchDatabase_NeverTakesOrRemovesAnExistingVolume(t *testing.T) {
	rt, db, secret, _ := setUpBranchDatabaseApp(t)
	volume := databaseVolumeNames(branchTestDatabase)[0]
	vols := newFakeVolumeManager(volume)
	rt.orphanedVolumes = vols
	setBranchDeployPolicy(t, rt, db, `{"mode":"all","database_strategy":"fresh"}`)
	pushOK(t, rt, secret, "sha1")
	if !databaseGone(t, db, branchTestDatabase) {
		t.Fatal("a database must not be created over an existing volume")
	}

	// A volume that shows up before the reconciler settled the database is not the branch's either.
	delete(vols.volumes, volume)
	pushOK(t, rt, secret, "sha2")
	vols.volumes[volume] = true
	pushOK(t, rt, secret, zeroSHA)
	if !databaseGone(t, db, branchTestDatabase) || !vols.volumes[volume] {
		t.Fatal("cleanup must remove the database and leave a volume it did not create")
	}

	delete(vols.volumes, volume)
	pushOK(t, rt, secret, "sha3")
	vols.volumes[volume] = true
	if err := db.SetDatabaseVolumeResolved(context.Background(), branchTestDatabase); err != nil {
		t.Fatal(err)
	}
	pushOK(t, rt, secret, zeroSHA)
	if vols.volumes[volume] {
		t.Fatal("the branch's own volume must be removed")
	}
}

func TestBranchDatabase_AppDeleteRemovesBranchDeploys(t *testing.T) {
	rt, db, secret, runtime := setUpBranchDatabaseApp(t)
	ctx := context.Background()
	setBranchDeployPolicy(t, rt, db, `{"mode":"all","database_strategy":"fresh"}`)
	pushOK(t, rt, secret, "sha1")
	runtime.containers[databaseContainerName(branchTestDatabase)] = &docker.ContainerState{ID: "c1", Name: databaseContainerName(branchTestDatabase), Running: true}
	runtime.removeErr = errors.New("docker is busy")
	if _, err := rt.deleteApp(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	row, err := db.GetBranchDeployBySlug(ctx, "web", "dev")
	if err != nil || row.Status != store.BranchDeployRemoving {
		t.Fatalf("a failed removal must stay marked: row=%+v err=%v", row, err)
	}
	// A deploy that was still running must not take the row back.
	row.Status = store.BranchDeployActive
	if err := db.UpdateBranchDeploy(ctx, *row); err != nil {
		t.Fatal(err)
	}
	seedApp(t, db, "web")
	if status, _ := rt.settleBranchDeploy(ctx, "web", "dev", "dev", "sha2", time.Now()); status != http.StatusConflict {
		t.Fatalf("status = %d, a new app of the same name must not inherit the old branch", status)
	}
	runtime.removeErr = nil
	if swept, err := rt.SweepStaleBranchDeploys(ctx); err != nil || swept != 1 {
		t.Fatalf("swept=%d err=%v, want 1 nil", swept, err)
	}
	if !databaseGone(t, db, branchTestDatabase) || databaseGone(t, db, "main") {
		t.Fatal("only the branch database must be removed")
	}
}

func TestBranchDatabase_PushTakesBackAFailedTeardown(t *testing.T) {
	rt, db, secret, runtime := setUpBranchDatabaseApp(t)
	setBranchDeployPolicy(t, rt, db, `{"mode":"all","database_strategy":"fresh"}`)
	pushOK(t, rt, secret, "sha1")
	runtime.containers[databaseContainerName(branchTestDatabase)] = &docker.ContainerState{ID: "c1", Name: databaseContainerName(branchTestDatabase), Running: true}
	runtime.removeErr = errors.New("docker is busy")
	sendBranchPush(rt, secret, "refs/heads/dev", zeroSHA)
	runtime.removeErr = nil
	// The next push fails before its database step, so only its start can clear the mark.
	fetch := rt.gitSourceFetch
	rt.gitSourceFetch = newFakeGitSourceFetch(&[]fakeGitSourceFetchCall{}, "", new(bool), errors.New("git is down"))
	sendBranchPush(rt, secret, "refs/heads/dev", "sha2")
	rt.gitSourceFetch = fetch
	if swept, err := rt.SweepStaleBranchDeploys(context.Background()); err != nil || swept != 0 {
		t.Fatalf("swept=%d err=%v, a branch in use must be kept", swept, err)
	}
	if databaseGone(t, db, branchTestDatabase) {
		t.Fatal("the sweep removed the database of a branch in use")
	}
}

func TestBranchDeploy_BusyBranchIsNotSweptOrTornDown(t *testing.T) {
	rt, db, secret, _ := setUpBranchDatabaseApp(t)
	setBranchDeployPolicy(t, rt, db, `{"mode":"all","database_strategy":"fresh"}`)
	pushOK(t, rt, secret, "sha1")
	row, err := db.GetBranchDeployBySlug(context.Background(), "web", "dev")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(envBranchDeployTTL, "1ns")
	release := lockBranchDeploy("web", "dev")
	if swept, err := rt.SweepStaleBranchDeploys(context.Background()); err != nil || swept != 0 {
		t.Fatalf("swept=%d err=%v while the branch is busy", swept, err)
	}
	done := make(chan int, 1)
	go func() {
		status, _ := rt.teardownBranchDeploy(context.Background(), *row)
		done <- status
	}()
	select {
	case <-done:
		t.Fatal("teardown ran while the branch was busy")
	case <-time.After(50 * time.Millisecond):
	}
	release()
	if status := <-done; status != http.StatusOK {
		t.Fatalf("status = %d", status)
	}
}
