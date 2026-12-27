package api

import (
	"context"
	"fmt"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// seedScratchOwners makes n pull request previews and n/4 branch deploys, each owning one database.
func seedScratchOwners(tb testing.TB, db *store.DB, n int) {
	tb.Helper()
	ctx := context.Background()
	const at = "2026-01-01T00:00:00Z"
	must := func(err error) {
		if err != nil {
			tb.Fatal(err)
		}
	}
	for i := range n {
		id := fmt.Sprintf("prev_%d", i)
		name := fmt.Sprintf("pr-db-%d", i)
		must(db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EnginePostgres, Version: "16"}))
		must(db.SavePreviewEnvironment(ctx, store.PreviewEnvironment{
			ID: id, AppName: "web", PRNumber: i + 1, PreviewAppID: fmt.Sprintf("web-pr-%d", i),
			Branch: "b", HeadSHA: "abc", Status: "running", CreatedAt: at, UpdatedAt: at,
		}))
		must(db.SavePreviewEphemeralDatabase(ctx, store.PreviewEphemeralDatabase{
			ID: "pedb_" + id, PreviewEnvironmentID: id, DatabaseName: name, SourceKey: "db",
			Engine: store.EnginePostgres, Version: "16", Status: store.PreviewEphemeralDatabaseStatusProvisioned,
			CreatedAt: at, UpdatedAt: at,
		}))
	}
	for i := range n / 4 {
		id := fmt.Sprintf("brd_%d", i)
		must(db.SaveBranchDeploy(ctx, store.BranchDeploy{
			ID: id, AppName: "web", Branch: fmt.Sprintf("f%d", i), Slug: fmt.Sprintf("f%d", i),
			DeployAppID: fmt.Sprintf("web-br-%d", i), Status: "running", CreatedAt: at, UpdatedAt: at,
		}))
		_, err := db.CreateBranchDeployDatabase(ctx, store.PreviewEphemeralDatabase{
			ID: fmt.Sprintf("brdb_%d", i), PreviewEnvironmentID: id, DatabaseName: fmt.Sprintf("br-db-%d", i), SourceKey: "db",
			Engine: store.EnginePostgres, Version: "16", Status: store.PreviewEphemeralDatabaseStatusProvisioned,
			CreatedAt: at, UpdatedAt: at,
		})
		must(err)
	}
}

func TestBackupCoverage_MarksPreviewAndBranchDatabasesScratch(t *testing.T) {
	rt, db, _ := newCoverageRouter(t, &fakeBackupProtection{}, &fakeOrphanedVolumeManager{})
	seedDatabaseForCoverage(t, db, "pg")
	seedScratchOwners(t, db, 4)

	apps, dbs, err := rt.scratchResourceNames(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 5 || len(dbs) != 5 || !dbs["pr-db-0"] || !dbs["br-db-0"] || dbs["pg"] {
		t.Fatalf("apps = %v, databases = %v", apps, dbs)
	}
}

func BenchmarkBackupCoverage200Previews(b *testing.B) {
	db := openTestDB(b)
	rt := NewRouter(discardLogger(), testBrand(), db, WithBackupProtection(&fakeBackupProtection{}, db))
	seedScratchOwners(b, db, 200)
	b.ResetTimer()
	for b.Loop() {
		if _, err := rt.buildCoverage(context.Background()); err != nil {
			b.Fatal(err)
		}
	}
}
