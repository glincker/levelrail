package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func putAs(rt *Router, token, path, body string) int {
	req := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec.Code
}

func TestSeedAccess_AppYAMLParentIsCheckedAtSaveAndUse(t *testing.T) {
	rt, db, secret, _ := setUpPreviewApp(t)
	seedDatabase(t, db, "prod")
	seedSucceededBackupForCloneRestore(t, db, "prod")
	runner := newFakeCloneRestoreRunner()
	rt.cloneRestoreRunner = runner
	const path = "/api/v1/apps/web/git-source"
	body := `{"repo_url":"https://github.com/org/web.git","branch":"main","databases":{"prod":{"engine":"postgres","version":"16","ephemeralInPreviews":true,"seedFrom":"latest"}}}`
	denied := stmtDoc("Deny", `"read:sensitive"`, `"database:prod"`)

	outsider := seedMatrixToken(t, db, "outsider", []string{AbilityRoot})
	attachDoc(t, db, denied, store.PrincipalTypeToken, "outsider")
	if code := putAs(rt, outsider, path, body); !routeDenied(t, code) {
		t.Fatalf("status = %d, a caller without access must not name the parent", code)
	}
	if gs, err := db.GetGitSource(context.Background(), "web"); err != nil || len(gs.Databases) != 0 {
		t.Fatalf("a refused request saved databases: %+v err=%v", gs, err)
	}
	owner := seedMatrixToken(t, db, "owner", []string{AbilityRoot})
	if code := putAs(rt, owner, path, body); code != http.StatusOK {
		t.Fatalf("status = %d, want 200 for a caller with access", code)
	}
	if !rt.seedSourceAllowed(context.Background(), "web", "prod") {
		t.Fatal("a saved seed by a caller with access must be allowed")
	}

	// The owner loses access after saving, so the next preview starts empty.
	attachDoc(t, db, denied, store.PrincipalTypeToken, "owner")
	sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 42, "sha1", "main"))
	if got := previewReason(t, db); !strings.Contains(got, "copying database prod is not approved") {
		t.Fatalf("status reason = %q", got)
	}
	if len(runner.calls) != 0 {
		t.Fatal("a backup was restored without access")
	}
}

func TestBranchDeploy_SharedPreviewPolicyKeepsProductionOut(t *testing.T) {
	rt, db, secret, builder := setUpPreviewApp(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "x", Port: 3000, Env: map[string]string{"API_MODE": "live", "DATABASE_URL": "postgres://prod"}}); err != nil {
		t.Fatal(err)
	}
	s := store.DefaultPreviewAppSettings("web")
	s.DatabaseStrategy = store.PreviewDatabaseStrategyShared
	if err := db.SavePreviewAppSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	setBranchDeployPolicy(t, rt, db, `{"mode":"all"}`)
	pushOK(t, rt, secret, "sha1")
	svc := builder.calls[len(builder.calls)-1].Service
	if _, leaked := svc.Env["DATABASE_URL"]; leaked || svc.Labels[spec.NoSharedDatabaseEnvLabel] == "" {
		t.Fatalf("production database settings reached the branch: env=%v labels=%v", svc.Env, svc.Labels)
	}
	if svc.Env["API_MODE"].Value != "live" {
		t.Fatalf("other variables must still be inherited: %v", svc.Env)
	}

	override := "postgres://staging"
	if err := db.SetServicePreviewEnvOverride(ctx, "web", "DATABASE_URL", &override); err != nil {
		t.Fatal(err)
	}
	pushOK(t, rt, secret, "sha2")
	if got := builder.calls[len(builder.calls)-1].Service.Env["DATABASE_URL"].Value; got != override {
		t.Fatalf("DATABASE_URL = %q, an explicit override must win", got)
	}
}

func TestSeedAccess_OldSeedDatabaseIsRefusedUntilSavedAgain(t *testing.T) {
	rt, db, secret, _ := setUpBranchDatabaseApp(t)
	ctx := context.Background()
	runner := newFakeCloneRestoreRunner()
	rt.cloneRestoreRunner = runner
	seedDatabase(t, db, "other")
	seedSucceededBackupForCloneRestore(t, db, "other")
	// Written straight to the store, as an older version left it.
	s := store.DefaultPreviewAppSettings("web")
	s.DatabaseStrategy, s.SeedDatabase = store.PreviewDatabaseStrategySeed, "other"
	if err := db.SavePreviewAppSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveBranchDeploySettings(ctx, store.BranchDeploySettings{AppName: "web", Mode: "all", DatabaseStrategy: store.PreviewDatabaseStrategySeed}); err != nil {
		t.Fatal(err)
	}
	pushOK(t, rt, secret, "sha1")
	if len(runner.calls) != 0 || !databaseGone(t, db, branchTestDatabase) {
		t.Fatal("an unchecked seed_database was used")
	}

	const path, body = "/api/v1/apps/web/preview-policy", `{"seed_database":"other"}`
	outsider := seedMatrixToken(t, db, "outsider", []string{AbilityRoot})
	attachDoc(t, db, stmtDoc("Deny", `"read:sensitive"`, `"database:other"`), store.PrincipalTypeToken, "outsider")
	putAs(rt, outsider, path, body)
	if rt.seedSourceAllowed(ctx, "web", "other") {
		t.Fatal("a caller without access approved the source")
	}
	if code := putAs(rt, seedMatrixToken(t, db, "owner", []string{AbilityRoot}), path, body); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	pushOK(t, rt, secret, "sha2")
	if c := runner.awaitCall(t); c.sourceDatabaseName != "other" {
		t.Fatalf("restore = %+v, want other", c)
	}
}
