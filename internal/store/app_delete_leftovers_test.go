package store

import (
	"context"
	"testing"
	"time"
)

func TestDeletedAppSchedulesDoNotReachTheNextApp(t *testing.T) {
	tests := []struct {
		name string
		drop func(ctx context.Context, db *DB) error
	}{
		{"hard delete", func(ctx context.Context, db *DB) error {
			return db.DeleteDesiredService(ctx, "web")
		}},
		{"soft delete then purge", func(ctx context.Context, db *DB) error {
			if err := db.DeleteDesiredService(WithKeptRevisions(ctx), "web"); err != nil {
				return err
			}
			return db.PurgeDeletedAppData(ctx, "web")
		}},
		{"soft delete then expiry", func(ctx context.Context, db *DB) error {
			if err := db.DeleteDesiredService(WithKeptRevisions(ctx), "web"); err != nil {
				return err
			}
			_, err := db.PurgeRecentlyDeleted(ctx, time.Now().Add(time.Hour))
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := openTestDB(t)
			ctx := context.Background()
			for _, name := range []string{"web", "prod"} {
				if err := db.SaveDesiredService(ctx, DesiredService{Name: name, Image: "img:v1", Port: 80}); err != nil {
					t.Fatal(err)
				}
			}
			if err := db.SetAppSchedule(ctx, "web", "0 2 * * *", "main", "UTC", true); err != nil {
				t.Fatal(err)
			}
			runAt := time.Now().Add(time.Hour)
			own, err := db.CreateScheduledDeploy(ctx, ScheduledDeploy{ServiceName: "web", Kind: ScheduledDeployKindImage, Image: "img:v1", RunAt: runAt})
			if err != nil {
				t.Fatal(err)
			}
			out, err := db.CreateScheduledDeploy(ctx, ScheduledDeploy{ServiceName: "prod", Kind: ScheduledDeployKindPromote, Image: "img:v1", SourceApp: "web", RunAt: runAt})
			if err != nil {
				t.Fatal(err)
			}
			if err := db.AddRecentlyDeleted(ctx, RecentlyDeleted{Kind: RecentlyDeletedApp, Name: "web", Snapshot: "{}", DeletedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}

			if err := tt.drop(ctx, db); err != nil {
				t.Fatal(err)
			}

			var schedules int
			if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM app_schedules WHERE service_name = 'web'`).Scan(&schedules); err != nil {
				t.Fatal(err)
			}
			if schedules != 0 {
				t.Errorf("app_schedules rows = %d, want 0", schedules)
			}
			if _, err := db.GetScheduledDeploy(ctx, "web", own.ID); err == nil {
				t.Error("the deleted app's pending deploy is still there")
			}
			got, err := db.GetScheduledDeploy(ctx, "prod", out.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != ScheduledDeployCanceled {
				t.Errorf("promotion from the deleted app: status = %q, want %q", got.Status, ScheduledDeployCanceled)
			}
		})
	}
}

// The service_domains release triggers free these; a domain added again must start clean.
func TestReleasedDomainDropsMaintenanceAndRedirect(t *testing.T) {
	const domain = "shop.example.com"
	tests := []struct {
		name    string
		release func(ctx context.Context, db *DB) error
	}{
		{"domain removed", func(ctx context.Context, db *DB) error {
			_, _, err := db.EditServiceDomains(ctx, "web", func([]string) ([]string, error) { return nil, nil })
			return err
		}},
		{"app deleted", func(ctx context.Context, db *DB) error {
			return db.DeleteDesiredService(ctx, "web")
		}},
		{"app soft deleted", func(ctx context.Context, db *DB) error {
			return db.DeleteDesiredService(WithKeptRevisions(ctx), "web")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := openTestDB(t)
			ctx := context.Background()
			if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{domain}}); err != nil {
				t.Fatal(err)
			}
			if err := db.SetDomainMaintenance(ctx, domain); err != nil {
				t.Fatal(err)
			}
			if err := db.SetDomainRedirect(ctx, domain, "https://example.com", DomainRedirectPermanent); err != nil {
				t.Fatal(err)
			}

			if err := tt.release(ctx, db); err != nil {
				t.Fatal(err)
			}

			on, err := db.GetDomainMaintenance(ctx, domain)
			if err != nil {
				t.Fatal(err)
			}
			_, redirected, err := db.GetDomainRedirect(ctx, domain)
			if err != nil {
				t.Fatal(err)
			}
			if on || redirected {
				t.Errorf("maintenance = %v, redirect = %v after release, want neither", on, redirected)
			}
		})
	}
}
