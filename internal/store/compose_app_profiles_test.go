package store

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestComposeAppProfiles(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)
	app := App{ID: "shop", Name: "shop", CreatedAt: now, UpdatedAt: now}
	if err := db.SaveApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	if got, err := db.GetComposeAppProfiles(ctx, "shop"); err != nil || got != nil {
		t.Fatalf("unset = %v, %v", got, err)
	}
	for _, want := range [][]string{{"debug"}, {"debug", "jobs"}, nil} {
		if err := db.SetComposeAppProfiles(ctx, "shop", want, "u1"); err != nil {
			t.Fatal(err)
		}
		if got, err := db.GetComposeAppProfiles(ctx, "shop"); err != nil || !slices.Equal(got, want) {
			t.Fatalf("got %v, %v, want %v", got, err, want)
		}
	}
	// A later app of the same name never inherits the choice.
	if err := db.SetComposeAppProfiles(ctx, "shop", []string{"debug"}, "u1"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM apps WHERE id = 'shop'`); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	if got, err := db.GetComposeAppProfiles(ctx, "shop"); err != nil || got != nil {
		t.Fatalf("after recreate = %v, %v", got, err)
	}
}

func TestComposeAppChangers(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)
	if err := db.SaveApp(ctx, App{ID: "shop", Name: "shop", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	check := func(step, wantProfiles, wantPath string) {
		t.Helper()
		if p, f, err := db.ComposeAppChangers(ctx, "shop"); err != nil || p != wantProfiles || f != wantPath {
			t.Fatalf("%s: changers = %q, %q, %v; want %q, %q", step, p, f, err, wantProfiles, wantPath)
		}
	}
	check("unset", "", "")
	for _, s := range []struct {
		step     string
		profiles []string
		by, want string
	}{
		{"chosen", []string{"jobs"}, "u1", "u1"},
		{"same list saved again", []string{"jobs"}, "u2", "u1"},
		{"turned off", nil, "u2", "u2"},
	} {
		if err := db.SetComposeAppProfiles(ctx, "shop", s.profiles, s.by); err != nil {
			t.Fatal(err)
		}
		check(s.step, s.want, "")
	}
	if err := db.SetComposeAppPathChanger(ctx, "shop", "u3"); err != nil {
		t.Fatal(err)
	}
	check("path", "u2", "u3")
	if err := db.SetComposeAppPathChanger(ctx, "gone", "u3"); err != nil {
		t.Fatalf("an app that is gone = %v", err)
	}
}
