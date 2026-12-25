package api

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestPreviewDatabase_LeavingSharedDetachesProduction(t *testing.T) {
	rt, db, _, _ := setUpBranchDatabaseApp(t)
	ctx := context.Background()
	seedApp(t, db, "web-pr-1")
	seedDatabase(t, db, "staging")
	apply := func(attached, strategy string) *store.DesiredService {
		t.Helper()
		if err := db.UpdateServiceDatabaseAttachment(ctx, "web-pr-1", &store.DatabaseAttachment{DatabaseName: attached, EnvVar: "DATABASE_URL", Field: "url"}); err != nil {
			t.Fatal(err)
		}
		s := store.PreviewAppSettings{DatabaseStrategy: strategy, SeedDatabase: "staging"}
		if _, _, err := rt.applyPreviewDatabaseStrategyReady(ctx, &store.PreviewEnvironment{ID: "p1"}, "web", "web-pr-1", store.GitSource{}, s, false); err != nil {
			t.Fatal(err)
		}
		svc, err := db.GetDesiredService(ctx, "web-pr-1")
		if err != nil {
			t.Fatal(err)
		}
		return svc
	}
	if svc := apply("main", store.PreviewDatabaseStrategyShared); svc.DatabaseAttachment == nil {
		t.Fatal("shared must keep the production database")
	}
	// The seed is refused, staging has no grant, and must still not leave production attached.
	for _, strategy := range []string{store.PreviewDatabaseStrategyNone, store.PreviewDatabaseStrategySeed} {
		before, _ := db.GetDesiredService(ctx, "web-pr-1")
		if svc := apply("main", strategy); svc.DatabaseAttachment != nil || svc.RestartNonce == before.RestartNonce {
			t.Fatalf("%s: production must be detached and the preview restarted: %+v", strategy, svc.DatabaseAttachment)
		}
	}
	if svc := apply("staging", store.PreviewDatabaseStrategyNone); svc.DatabaseAttachment == nil {
		t.Fatal("a database attached by hand must stay")
	}
}

func TestSoftDelete_ReportsLostBranchDatabases(t *testing.T) {
	rt, db, secret, _ := setUpBranchDatabaseApp(t)
	ctx := context.Background()
	setBranchDeployPolicy(t, rt, db, `{"mode":"all","database_strategy":"fresh"}`)
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(rt.undoLostCategories(ctx, *svc), undoBranchDatabases) {
		t.Fatal("nothing is lost before a branch database exists")
	}
	pushOK(t, rt, secret, "sha1")
	if got := rt.undoLostCategories(ctx, *svc); !slices.Contains(got, undoBranchDatabases) {
		t.Fatalf("lost = %v, want %s", got, undoBranchDatabases)
	}
}

func TestBranchDatabase_KeptCopyNeedsNoGrantAndNewRulesReplaceIt(t *testing.T) {
	rt, db, secret, _ := setUpBranchDatabaseApp(t)
	ctx := context.Background()
	runner := newFakeCloneRestoreRunner()
	rt.cloneRestoreRunner = runner
	seedDatabase(t, db, "other")
	seedSucceededBackupForCloneRestore(t, db, "other")
	setBranchDeployPolicy(t, rt, db, `{"mode":"all","database_strategy":"seed"}`)
	putAs(rt, seedMatrixToken(t, db, "owner", []string{AbilityRoot}), "/api/v1/apps/web/preview-policy", `{"seed_database":"other"}`)
	pushOK(t, rt, secret, "sha1")
	runner.awaitCall(t)

	attachDoc(t, db, stmtDoc("Deny", `"read:sensitive"`, `"database:other"`), store.PrincipalTypeToken, "owner")
	if rt.seedSourceAllowed(ctx, "web", "other") {
		t.Fatal("the grant must be gone")
	}
	reason := func(sha string) string {
		t.Helper()
		pushOK(t, rt, secret, sha)
		row, err := db.GetBranchDeployBySlug(ctx, "web", "dev")
		if err != nil {
			t.Fatal(err)
		}
		return row.StatusReason
	}
	if got := reason("sha2"); !strings.Contains(got, "kept the branch database") || len(runner.calls) != 0 {
		t.Fatalf("reason = %q, an existing copy must be kept without copying again", got)
	}

	rule := store.MaskingRule{ID: "r1", Target: "public.users.email", Kind: "null", Params: "{}"}
	if _, err := db.SaveMaskingRuleset(ctx, store.MaskingRuleset{ID: "rs1", DatabaseName: "other"}, []store.MaskingRule{rule}); err != nil {
		t.Fatal(err)
	}
	if got := reason("sha3"); !strings.Contains(got, "copied before masking rules existed and was removed") {
		t.Fatalf("reason = %q, an unmasked copy must go once rules exist", got)
	}
}

// renamingRuntime runs onRemove when a container is removed.
type renamingRuntime struct {
	*fakePreviewDBRuntime
	onRemove func()
}

func (r *renamingRuntime) Remove(ctx context.Context, id string, force bool) error {
	r.onRemove()
	return r.fakePreviewDBRuntime.Remove(ctx, id, force)
}

func TestBranchDatabase_TeardownRereadsOwnershipBeforeVolumes(t *testing.T) {
	rt, db, secret, runtime := setUpBranchDatabaseApp(t)
	ctx := context.Background()
	volume := databaseVolumeNames(branchTestDatabase)[0]
	vols := newFakeVolumeManager()
	rt.orphanedVolumes = vols
	setBranchDeployPolicy(t, rt, db, `{"mode":"all","database_strategy":"fresh"}`)
	pushOK(t, rt, secret, "sha1")
	if err := db.SetDatabaseVolumeResolved(ctx, branchTestDatabase); err != nil {
		t.Fatal(err)
	}
	vols.volumes[volume] = true
	name := databaseContainerName(branchTestDatabase)
	runtime.containers[name] = &docker.ContainerState{ID: "c1", Name: name, Running: true}
	replaced := false
	swap := &renamingRuntime{fakePreviewDBRuntime: runtime, onRemove: func() {
		if replaced {
			return
		}
		replaced = true
		if d, err := db.GetDesiredDatabase(ctx, branchTestDatabase); err != nil || !d.Suspended {
			t.Errorf("database must be suspended before its container goes: %+v err=%v", d, err)
		}
		if err := db.DeleteDesiredDatabase(ctx, branchTestDatabase); err != nil {
			t.Error(err)
		}
		seedDatabase(t, db, branchTestDatabase)
		if err := db.SetDatabaseVolumeResolved(ctx, branchTestDatabase); err != nil {
			t.Error(err)
		}
	}}
	rt.execRuntime = func(string) (docker.Runtime, error) { return swap, nil }
	pushOK(t, rt, secret, zeroSHA)
	if !replaced || !vols.volumes[volume] || databaseGone(t, db, branchTestDatabase) {
		t.Fatalf("replaced=%v: the new owner's volume and database must stay", replaced)
	}
}

// labelSavingBuilder saves labels like the real pipeline does.
type labelSavingBuilder struct{ *sequencedBuilder }

func (b labelSavingBuilder) DeploySpec(ctx context.Context, req deploy.MultiRequest, p func(string, build.ProgressEvent)) ([]deploy.ServiceOutcome, error) {
	out, err := b.sequencedBuilder.DeploySpec(ctx, req, p)
	for _, o := range out {
		if serr := b.db.SaveDesiredService(ctx, store.DesiredService{Name: o.ServiceName, Image: b.tag, Port: 80, Labels: req.Services[o.ServiceKey].Labels}); serr != nil {
			return nil, serr
		}
	}
	return out, err
}

func TestDeployPreviewMulti_RestartsOnlyNewlyFilteredServices(t *testing.T) {
	rt, db, _, seq := setUpPreviewApp(t)
	ctx := context.Background()
	rt.builder = labelSavingBuilder{seq}
	gs := store.GitSource{Services: map[string]spec.Service{"api": {Port: 80}, "web": {Port: 80}}}
	vars := previewEnvVars{PRNumber: 3, Branch: "feat"}
	run := func() {
		t.Helper()
		if _, _, err := rt.deployPreviewMulti(ctx, "web", "web-pr-3", gs, "/tmp/src", "abc123", "", vars); err != nil {
			t.Fatal(err)
		}
	}
	nonce := func(name string) string {
		t.Helper()
		svc, err := db.GetDesiredService(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		return svc.RestartNonce
	}
	run()
	// api was deployed before the limit existed.
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web-pr-3-api", Image: "x", Port: 80}); err != nil {
		t.Fatal(err)
	}
	api, web := nonce("web-pr-3-api"), nonce("web-pr-3-web")
	run()
	if nonce("web-pr-3-api") == api || nonce("web-pr-3-web") != web {
		t.Fatal("only the service that still held shared variables must restart")
	}
}
