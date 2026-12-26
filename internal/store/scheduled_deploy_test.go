package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestScheduledDeployLifecycle(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)

	mk := func(app string, at time.Time) ScheduledDeploy {
		d, err := db.CreateScheduledDeploy(ctx, ScheduledDeploy{ServiceName: app, Kind: ScheduledDeployKindImage, Image: "img:v2", RunAt: at})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		return d
	}
	a := mk("web", base)
	b := mk("web", base.Add(time.Hour))
	mk("api", base)

	got, err := db.GetScheduledDeploy(ctx, "web", a.ID)
	if err != nil || got.Status != ScheduledDeployPending || !got.RunAt.Equal(base) {
		t.Fatalf("get = %+v, %v", got, err)
	}
	if _, err := db.GetScheduledDeploy(ctx, "api", a.ID); !errors.Is(err, ErrScheduledDeployNotFound) {
		t.Fatalf("cross-app get err = %v, want not found", err)
	}

	list, _ := db.ListScheduledDeploys(ctx, "web", nil, 0)
	if len(list) != 2 {
		t.Fatalf("list web = %d, want 2", len(list))
	}

	tests := []struct {
		name string
		now  time.Time
		want int
	}{
		{"before any", base.Add(-time.Minute), 0},
		{"first due", base.Add(time.Second), 2},
		{"both web due", base.Add(2 * time.Hour), 3},
	}
	for _, tc := range tests {
		due, err := db.ListDueScheduledDeploys(ctx, tc.now, tc.now.Add(-time.Hour))
		if err != nil || len(due) != tc.want {
			t.Errorf("%s: due = %d, %v; want %d", tc.name, len(due), err, tc.want)
		}
	}

	if err := db.ClaimScheduledDeploy(ctx, a.ID, base); err != nil {
		t.Fatalf("claim: %v", err)
	}
	if err := db.ClaimScheduledDeploy(ctx, a.ID, base); !errors.Is(err, ErrScheduledDeployNotPending) {
		t.Fatalf("second claim err = %v, want not pending", err)
	}
	if err := db.FinishScheduledDeploy(ctx, a.ID, ScheduledDeployFired, "ok", "", base); err != nil {
		t.Fatalf("finish: %v", err)
	}
	if _, err := db.CancelScheduledDeploy(ctx, "web", a.ID, base); !errors.Is(err, ErrScheduledDeployNotPending) {
		t.Fatalf("cancel fired err = %v", err)
	}
	c, err := db.CancelScheduledDeploy(ctx, "web", b.ID, base)
	if err != nil || c.Status != ScheduledDeployCanceled || c.FinishedAt == nil {
		t.Fatalf("cancel = %+v, %v", c, err)
	}
	fired, _ := db.ListScheduledDeploys(ctx, "web", []string{ScheduledDeployFired}, 0)
	if len(fired) != 1 || fired[0].Reason != "ok" {
		t.Fatalf("fired filter = %+v", fired)
	}
}

func TestRequeueScheduledDeploy(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	d, err := db.CreateScheduledDeploy(ctx, ScheduledDeploy{ServiceName: "web", Kind: ScheduledDeployKindPromote, Image: "img:v2", RunAt: at, PromoteEnv: `{}`})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.RequeueScheduledDeploy(ctx, d.ID, at); !errors.Is(err, ErrScheduledDeployNotPending) {
		t.Fatalf("requeue of an unclaimed row err = %v, want refused", err)
	}
	if err := db.ClaimScheduledDeploy(ctx, d.ID, at); err != nil {
		t.Fatal(err)
	}
	if err := db.RequeueScheduledDeploy(ctx, d.ID, at); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetScheduledDeploy(ctx, "web", d.ID)
	if err != nil || got.Status != ScheduledDeployPending || got.FinishedAt != nil || got.PromoteEnv != `{}` {
		t.Fatalf("after requeue = %+v, %v; want pending with its env kept", got, err)
	}
}

func TestScheduledPromotionDropsEnvSnapshotWhenDone(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	want := ScheduledDeploy{ServiceName: "web-prod", Kind: ScheduledDeployKindPromote, Image: "img@sha256:1", RunAt: at,
		SourceApp: "web-staging", EnvironmentID: "env_prod", ReleaseID: "rel_1", IncludeEnv: true, PromoteEnv: `{"added":{"A":"1"}}`, BatchID: "b1"}
	for _, tc := range []struct {
		name string
		end  func(id string) error
	}{
		{"canceled", func(id string) error { _, err := db.CancelScheduledDeploy(ctx, "web-prod", id, at); return err }},
		{"finished", func(id string) error {
			if err := db.ClaimScheduledDeploy(ctx, id, at); err != nil {
				return err
			}
			if d, err := db.GetScheduledDeploy(ctx, "web-prod", id); err != nil || d.PromoteEnv == "" {
				t.Errorf("claimed row lost its env diff: %+v, %v", d, err)
			}
			return db.FinishScheduledDeploy(ctx, id, ScheduledDeployFired, "ok", "", at)
		}},
	} {
		created, err := db.CreateScheduledDeploy(ctx, want)
		if err != nil {
			t.Fatalf("%s: create: %v", tc.name, err)
		}
		got, err := db.GetScheduledDeploy(ctx, "web-prod", created.ID)
		if err != nil || got.SourceApp != want.SourceApp || got.EnvironmentID != want.EnvironmentID || got.ReleaseID != want.ReleaseID ||
			!got.IncludeEnv || got.PromoteEnv != want.PromoteEnv || got.BatchID != want.BatchID {
			t.Fatalf("%s: round trip = %+v, %v", tc.name, got, err)
		}
		if err := tc.end(created.ID); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got, err = db.GetScheduledDeploy(ctx, "web-prod", created.ID); err != nil || got.PromoteEnv != "" || got.SourceApp != want.SourceApp {
			t.Errorf("%s: after = %+v, %v; want the env diff gone and the rest kept", tc.name, got, err)
		}
	}
}
