package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestGitPushRemote_ComposeAppRowEndsWithTheApp(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	app := App{ID: "stack", Name: "stack", CreatedAt: now.Format(time.RFC3339), UpdatedAt: now.Format(time.RFC3339)}
	if err := db.SaveGitPushRemoteToken(ctx, "stack", "h0", "main", now); err == nil {
		t.Fatal("saved a remote for an app that does not exist")
	}
	if err := db.SaveApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveGitPushRemoteToken(ctx, "stack", "h1", "main", now); err != nil {
		t.Fatal(err)
	}
	if err := db.SetGitPushRemoteBranch(ctx, "stack", "release"); err != nil {
		t.Fatal(err)
	}
	// A rotation replaces the token and keeps the branch.
	if err := db.SaveGitPushRemoteToken(ctx, "stack", "h2", "main", now); err != nil {
		t.Fatal(err)
	}
	if rm, err := db.GetGitPushRemote(ctx, "stack"); err != nil || rm.TokenHash != "h2" || rm.Branch != "release" {
		t.Fatalf("remote = %+v, %v", rm, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM apps WHERE id = 'stack'`); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetGitPushRemote(ctx, "stack"); !errors.Is(err, ErrGitPushRemoteNotFound) {
		t.Fatalf("a new app of the same name got the old remote: %v", err)
	}
}
