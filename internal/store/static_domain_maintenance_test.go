package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestReleasedStaticOrStandaloneDomainSettlesMaintenanceWindow(t *testing.T) {
	const domain = "docs.example.com"
	static := func(ctx context.Context, db *DB) error {
		return db.SaveStaticSite(ctx, StaticSite{Name: "docs", Domains: []string{domain}, RootDir: "/srv/docs"})
	}
	releases := []struct {
		name    string
		claim   func(ctx context.Context, db *DB) error
		release func(ctx context.Context, db *DB) error
		keeps   bool
	}{
		{"site deleted", static, func(ctx context.Context, db *DB) error {
			return db.DeleteStaticSite(ctx, "docs")
		}, false},
		{"site domain removed", static, func(ctx context.Context, db *DB) error {
			return db.SaveStaticSite(ctx, StaticSite{Name: "docs", RootDir: "/srv/docs"})
		}, false},
		{"site redeployed", static, static, true},
		{"standalone deleted", func(ctx context.Context, db *DB) error {
			return db.CreateStandaloneDomain(ctx, StandaloneDomain{Domain: domain, Target: "127.0.0.1:3000", TargetKind: "port"})
		}, func(ctx context.Context, db *DB) error {
			return db.DeleteStandaloneDomain(ctx, domain)
		}, false},
	}
	for _, tt := range releases {
		t.Run(tt.name, func(t *testing.T) {
			for _, ongoing := range []bool{true, false} {
				db := openTestDB(t)
				ctx := context.Background()
				if err := tt.claim(ctx, db); err != nil {
					t.Fatal(err)
				}
				now := time.Now().UTC()
				w, err := db.InsertMaintenanceWindow(ctx, MaintenanceWindow{
					Title: "Upgrade", Scope: MaintenanceScopeApp, Target: "docs",
					StartsAt: now.Add(-time.Hour), EndsAt: now.Add(48 * time.Hour), Ongoing: ongoing,
				})
				if err != nil {
					t.Fatal(err)
				}
				if err := db.SaveDomainMaintenance(ctx, DomainMaintenance{Domain: domain, WindowID: w.ID, StartedAt: now}); err != nil {
					t.Fatal(err)
				}

				if err := tt.release(ctx, db); err != nil {
					t.Fatal(err)
				}

				got, err := db.GetMaintenanceWindow(ctx, w.ID)
				switch {
				case tt.keeps:
					if err != nil || got.Ongoing != ongoing || !got.EndsAt.After(now.Add(time.Hour)) {
						t.Errorf("ongoing=%t: window = %+v, err = %v, want it untouched", ongoing, got, err)
					}
					if on, err := db.GetDomainMaintenance(ctx, domain); err != nil || !on {
						t.Errorf("ongoing=%t: maintenance = %t, err = %v, want it kept", ongoing, on, err)
					}
				case ongoing:
					if err != nil || got.Ongoing || got.EndsAt.After(time.Now().Add(time.Minute)) {
						t.Errorf("ongoing window = %+v, err = %v, want it resolved", got, err)
					}
				default:
					if !errors.Is(err, ErrMaintenanceWindowNotFound) {
						t.Errorf("dated window err = %v, want it cancelled", err)
					}
				}
			}
		})
	}
}
