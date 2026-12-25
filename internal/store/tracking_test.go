package store

import (
	"errors"
	"testing"
	"time"
)

func seedTrackingLink(t *testing.T, db *DB, at time.Time) {
	t.Helper()
	ctx := t.Context()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "web:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateTrackingConnection(ctx, TrackingConnection{ID: "c1", Name: "errors", Provider: "glitchtip", BaseURL: "https://e.example.com", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAppIntegration(ctx, AppIntegration{ID: "a1", ServiceName: "web", IntegrationKey: "glitchtip", CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateTrackingLink(ctx, TrackingLink{ID: "l1", ServiceName: "web", ConnectionID: "c1", AttachmentID: "a1", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
}

func seedTrackingDeploy(t *testing.T, db *DB, id, source, status string, at time.Time) {
	t.Helper()
	if err := db.SaveDeployAttempt(t.Context(), DeployAttempt{ID: id, ServiceName: "web", Image: "web:" + id, CommitSHA: "sha-" + id, Source: source, Status: status, StartedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishDeployAttempt(t.Context(), id, status, at, ""); err != nil {
		t.Fatal(err)
	}
}

func TestPendingTrackingReleases(t *testing.T) {
	db, ctx := openTestDB(t), t.Context()
	linked := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	seedTrackingLink(t, db, linked)
	seedTrackingDeploy(t, db, "old", DeployAttemptSourceImage, DeployAttemptStatusSucceeded, linked.Add(-time.Hour))
	seedTrackingDeploy(t, db, "bad", DeployAttemptSourceImage, DeployAttemptStatusFailed, linked.Add(time.Minute))
	seedTrackingDeploy(t, db, "again", DeployAttemptSourceRestart, DeployAttemptStatusSucceeded, linked.Add(2*time.Minute))
	seedTrackingDeploy(t, db, "new", DeployAttemptSourceImage, DeployAttemptStatusSucceeded, linked.Add(3*time.Minute))

	now := linked.Add(time.Hour)
	lease := now.Add(10 * time.Minute)
	list, err := db.PendingTrackingReleases(ctx, now, 2, 10)
	if err != nil || len(list) != 1 || list[0].DeployID != "new" || list[0].CommitSHA != "sha-new" {
		t.Fatalf("pending = %+v, %v, want only the new deploy", list, err)
	}
	first := list[0]
	if ok, err := db.ClaimTrackingRelease(ctx, first, "v", lease); err != nil || !ok {
		t.Fatalf("claim = %t, %v", ok, err)
	}
	if ok, _ := db.ClaimTrackingRelease(ctx, first, "v", lease); ok {
		t.Fatal("a second control plane claimed the same try")
	}
	due := func(at time.Time) []PendingTrackingRelease {
		t.Helper()
		if err := db.ReleaseTrackingClaims(ctx, at); err != nil {
			t.Fatal(err)
		}
		list, err := db.PendingTrackingReleases(ctx, at, 2, 10)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	if list = due(now); len(list) != 0 {
		t.Fatalf("a deploy being sent is pending: %+v", list)
	}
	// A crash after the claim leaves it held until the lease ends, then it comes back until the tries run out.
	list = due(lease)
	if len(list) != 1 || list[0].Attempts != 1 {
		t.Fatalf("after a crash = %+v, want one retry", list)
	}
	if ok, _ := db.ClaimTrackingRelease(ctx, list[0], "v", lease.Add(time.Minute)); !ok {
		t.Fatal("retry was not claimed")
	}
	// The control plane that lost its lease must not settle the new claim.
	if err := db.FinishTrackingRelease(ctx, first, TrackingOutcome{Status: TrackingReleaseSent, Attempts: 1}); err != nil {
		t.Fatal(err)
	}
	if rel, _ := db.ListTrackingReleases(ctx, "l1", "new", 5); len(rel) != 1 || rel[0].Status != TrackingReleaseClaimed {
		t.Fatalf("a stale answer settled the claim: %+v", rel)
	}
	if list = due(lease.Add(time.Hour)); len(list) != 0 {
		t.Fatalf("tries ran out but still pending: %+v", list)
	}
	rel, err := db.ListTrackingReleases(ctx, "l1", "new", 5)
	if err != nil || len(rel) != 1 || rel[0].NewErrors != -1 {
		t.Fatalf("releases = %+v, %v, want an unknown error count", rel, err)
	}
}

func TestPendingTrackingReleasesWaitAndShare(t *testing.T) {
	db, ctx := openTestDB(t), t.Context()
	linked := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	seedTrackingLink(t, db, linked)
	if err := db.CreateTrackingConnection(ctx, TrackingConnection{ID: "c2", Name: "notes", Provider: "grafana", CreatedAt: linked}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateTrackingLink(ctx, TrackingLink{ID: "l2", ServiceName: "web", ConnectionID: "c2", CreatedAt: linked}); err != nil {
		t.Fatal(err)
	}
	seedTrackingDeploy(t, db, "d1", DeployAttemptSourceImage, DeployAttemptStatusSucceeded, linked.Add(time.Minute))
	seedTrackingDeploy(t, db, "d2", DeployAttemptSourceImage, DeployAttemptStatusSucceeded, linked.Add(2*time.Minute))
	now := linked.Add(time.Hour)

	list, err := db.PendingTrackingReleases(ctx, now, 5, 1)
	if err != nil || len(list) != 2 || list[0].LinkID == list[1].LinkID || list[0].DeployID != "d1" || list[1].DeployID != "d1" {
		t.Fatalf("pending = %+v, %v, want the oldest deploy of each connection", list, err)
	}
	if ok, err := db.ClaimTrackingRelease(ctx, list[0], "v", now.Add(time.Minute)); err != nil || !ok {
		t.Fatalf("claim = %t, %v", ok, err)
	}
	if err := db.FinishTrackingRelease(ctx, list[0], TrackingOutcome{Status: TrackingReleaseFailed, Error: "no", Attempts: 1, RetryAt: now.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if early, err := db.PendingTrackingReleases(ctx, now, 5, 10); err != nil || len(early) != 3 {
		t.Fatalf("before the wait is over = %+v, %v, want 3", early, err)
	}
	if later, err := db.PendingTrackingReleases(ctx, now.Add(time.Minute), 5, 10); err != nil || len(later) != 4 {
		t.Fatalf("after the wait = %+v, %v, want 4", later, err)
	}
}

func TestClaimTrackingProjectCooldown(t *testing.T) {
	db, ctx := openTestDB(t), t.Context()
	now := time.Now().UTC()
	seedTrackingLink(t, db, now)
	if err := db.CreateTrackingConnection(ctx, TrackingConnection{ID: "c2", Name: "other", Provider: "posthog", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	claim := func(conn string, at time.Time) bool {
		t.Helper()
		ok, err := db.ClaimTrackingProject(ctx, "web", conn, at, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !claim("c1", now) || claim("c1", now) || claim("c2", now.Add(time.Second)) {
		t.Fatal("the cooldown must hold for the whole app")
	}
	if err := db.SaveTrackingProject(ctx, "web", "c1", TrackingProject{ID: "7", Slug: "web"}); err != nil {
		t.Fatal(err)
	}
	if p, err := db.GetTrackingProject(ctx, "web", "c1"); err != nil || p.ID != "7" || p.Slug != "web" {
		t.Fatalf("project = %+v, %v", p, err)
	}
	if !claim("c1", now.Add(2*time.Minute)) {
		t.Fatal("still refused after the cooldown")
	}
	if p, _ := db.GetTrackingProject(ctx, "web", "c1"); p.ID != "" {
		t.Fatalf("a new claim kept the old project: %+v", p)
	}
}

func TestTrackingDeletes(t *testing.T) {
	db, ctx := openTestDB(t), t.Context()
	seedTrackingLink(t, db, time.Now().UTC())
	if err := db.CreateTrackingConnection(ctx, TrackingConnection{ID: "c2", Name: "errors"}); !errors.Is(err, ErrTrackingConnectionExists) {
		t.Fatalf("duplicate name = %v", err)
	}
	if err := db.DeleteTrackingConnection(ctx, "c1"); !errors.Is(err, ErrTrackingConnectionInUse) {
		t.Fatalf("delete in use = %v", err)
	}
	if err := db.DeleteAppIntegration(ctx, "a1"); err != nil {
		t.Fatal(err)
	}
	if links, _ := db.ListTrackingLinks(ctx); len(links) != 0 {
		t.Fatalf("link outlived its integration: %+v", links)
	}
	if err := db.DeleteTrackingConnection(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteTrackingConnection(ctx, "c1"); !errors.Is(err, ErrTrackingConnectionNotFound) {
		t.Fatalf("second delete = %v", err)
	}
}
