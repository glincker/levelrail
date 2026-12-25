package store

import (
	"context"
	"slices"
	"testing"
)

func TestDashboardURL_RoundTrip(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	got, err := db.GetDashboardURL(ctx)
	if err != nil || got != "" {
		t.Fatalf("GetDashboardURL() on fresh db = %q, %v; want empty, nil", got, err)
	}

	for _, want := range []string{"https://dash.example.com", ""} {
		if err := db.SetDashboardURL(ctx, want); err != nil {
			t.Fatalf("SetDashboardURL(%q) error = %v", want, err)
		}
		got, err := db.GetDashboardURL(ctx)
		if err != nil {
			t.Fatalf("GetDashboardURL() error = %v", err)
		}
		if got != want {
			t.Errorf("GetDashboardURL() = %q, want %q", got, want)
		}
	}
}

func TestDashboardURL_SurvivesIngressSettingsUpdate(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	if err := db.SetDashboardURL(ctx, "https://dash.example.com"); err != nil {
		t.Fatalf("SetDashboardURL() error = %v", err)
	}
	if err := db.UpdateIngressSettings(ctx, IngressSettings{PrimaryDomain: "dash.example.com"}); err != nil {
		t.Fatalf("UpdateIngressSettings() error = %v", err)
	}
	got, err := db.GetDashboardURL(ctx)
	if err != nil {
		t.Fatalf("GetDashboardURL() error = %v", err)
	}
	if got != "https://dash.example.com" {
		t.Errorf("GetDashboardURL() = %q, want it untouched by UpdateIngressSettings", got)
	}
}

func TestPreviousDashboardHosts(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	move := func(host string) {
		t.Helper()
		if err := db.UpdateIngressSettings(ctx, IngressSettings{PrimaryDomain: host}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want ...string) {
		t.Helper()
		got, err := db.PreviousDashboardHosts(ctx)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("PreviousDashboardHosts() = %v, %v; want %v", got, err, want)
		}
	}
	move("a.example.com")
	check()
	move("typo.example.com")
	move("b.example.com")
	check("a.example.com", "typo.example.com")
	move("b.example.com")
	check("a.example.com", "typo.example.com")

	if err := db.RetirePreviousDashboardHosts(ctx, "typo.example.com"); err != nil {
		t.Fatal(err)
	}
	check("a.example.com", "typo.example.com")
	if err := db.RetirePreviousDashboardHosts(ctx, "b.example.com"); err != nil {
		t.Fatal(err)
	}
	check()

	move("c.example.com")
	check("b.example.com")
	move("")
	check()
}
