package store

import (
	"context"
	"testing"
)

func TestAppDNSProxiedOverride(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if _, set, err := db.GetAppDNSProxied(ctx, "web"); err != nil || set {
		t.Fatalf("fresh app: set=%v err=%v", set, err)
	}
	on, off := true, false
	if err := db.SetAppDNSProxied(ctx, "web", &on, "admin"); err != nil {
		t.Fatal(err)
	}
	if v, set, _ := db.GetAppDNSProxied(ctx, "web"); !set || !v {
		t.Fatalf("after on: v=%v set=%v", v, set)
	}
	if err := db.SetAppDNSProxied(ctx, "web", &off, "admin"); err != nil {
		t.Fatal(err)
	}
	if v, set, _ := db.GetAppDNSProxied(ctx, "web"); !set || v {
		t.Fatalf("after off: v=%v set=%v", v, set)
	}
	if err := db.SetAppDNSProxied(ctx, "web", nil, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, set, _ := db.GetAppDNSProxied(ctx, "web"); set {
		t.Fatal("override survived a clear")
	}
}

func TestAppPurgeOnDeployDefaultsOn(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if on, err := db.GetAppPurgeOnDeploy(ctx, "web"); err != nil || !on {
		t.Fatalf("fresh app: on=%v err=%v", on, err)
	}
	if err := db.SetAppPurgeOnDeploy(ctx, "web", false, "admin"); err != nil {
		t.Fatal(err)
	}
	if on, _ := db.GetAppPurgeOnDeploy(ctx, "web"); on {
		t.Fatal("opt-out not saved")
	}
}
