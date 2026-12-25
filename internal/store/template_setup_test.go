package store

import (
	"context"
	"maps"
	"testing"
	"time"
)

func TestSetupHold_NeverTouchesAnAdminGate(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if held, err := db.HoldAppForSetup(ctx, "blog-ghost"); err != nil || !held {
		t.Fatalf("HoldAppForSetup() = %v, %v", held, err)
	}
	if g, ok, err := db.GetAppLoginGate(ctx, "blog-ghost"); err != nil || !ok || !g.Enabled || !g.SetupHold {
		t.Fatalf("held gate = %+v, %v, %v", g, ok, err)
	}
	// An administrator takes the gate over, so a release must leave it closed.
	if err := db.SetAppLoginGate(ctx, AppLoginGate{App: "blog-ghost", Enabled: true, Allow: LoginGateAllowAdmins}); err != nil {
		t.Fatal(err)
	}
	if released, err := db.ReleaseSetupHold(ctx, "blog-ghost"); err != nil || released {
		t.Fatalf("release of an admin gate = %v, %v", released, err)
	}
	if held, err := db.HoldAppForSetup(ctx, "blog-ghost"); err != nil || held {
		t.Fatalf("hold over an admin gate = %v, %v", held, err)
	}
	if g, _, _ := db.GetAppLoginGate(ctx, "blog-ghost"); !g.Enabled || g.Allow != LoginGateAllowAdmins || g.SetupHold {
		t.Fatalf("admin gate changed: %+v", g)
	}

	if _, err := db.HoldAppForSetup(ctx, "wiki-wiki"); err != nil {
		t.Fatal(err)
	}
	if released, err := db.ReleaseSetupHold(ctx, "wiki-wiki"); err != nil || !released {
		t.Fatalf("ReleaseSetupHold() = %v, %v", released, err)
	}
	if released, err := db.ReleaseSetupHold(ctx, "wiki-wiki"); err != nil || released {
		t.Fatalf("second release = %v, %v", released, err)
	}
}

func TestAppEmailAttachment_EnvMapRoundTrip(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	want := map[string]string{"MAIL_HOST": "{host}"}
	for name, m := range map[string]map[string]string{"plain": nil, "mapped": want} {
		if err := db.SaveDesiredService(ctx, DesiredService{Name: name, Image: "i", Port: 80}); err != nil {
			t.Fatal(err)
		}
		if err := db.AddAppEmailAttachment(ctx, AppEmailAttachment{AppName: name, ProviderID: "p", EnvMap: m, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		got, err := db.GetAppEmailAttachment(ctx, name)
		if err != nil || !maps.Equal(got.EnvMap, m) {
			t.Errorf("%s: env map = %v, %v", name, got.EnvMap, err)
		}
	}
}
