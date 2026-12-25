package store

import (
	"errors"
	"testing"
	"time"
)

func TestGitSourceReliabilityTracksWebhookPollAndHead(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	if err := db.SetGitSourceWebhookState(ctx, "ghost", GitWebhookFailed, "x", time.Now()); err != nil {
		t.Fatalf("a source that does not exist must not create a row: %v", err)
	}
	if r, err := db.GetGitSourceReliability(ctx, "ghost"); err != nil || r.WebhookState != "" {
		t.Fatalf("ghost = %+v, %v", r, err)
	}

	if err := db.SaveGitSource(ctx, GitSource{ServiceName: "web", RepoURL: "https://github.com/org/web.git", Branch: "main", BuildType: "dockerfile"}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 20, 9, 0, 0, 0, time.UTC)
	if err := db.SetGitSourceWebhookState(ctx, "web", GitWebhookFailed, "permission denied", at); err != nil {
		t.Fatal(err)
	}
	if err := db.NoteGitSourceHead(ctx, "web", "sha1", at.Add(time.Minute), false); err != nil {
		t.Fatal(err)
	}
	if err := db.SetGitSourcePollResult(ctx, "web", at.Add(2*time.Minute), "unreachable"); err != nil {
		t.Fatal(err)
	}
	r, err := db.GetGitSourceReliability(ctx, "web")
	if err != nil || r.WebhookState != GitWebhookFailed || r.WebhookError != "permission denied" || r.LastSeenHead != "sha1" || r.PollError != "unreachable" || !r.LastWebhookAt.IsZero() {
		t.Fatalf("r = %+v, %v", r, err)
	}

	if err := db.NoteGitSourceHead(ctx, "web", "sha2", at.Add(3*time.Minute), true); err != nil {
		t.Fatal(err)
	}
	if err := db.SetGitSourceWebhookState(ctx, "web", GitWebhookRegistered, "", at.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	r, _ = db.GetGitSourceReliability(ctx, "web")
	if r.LastSeenHead != "sha2" || r.LastWebhookAt.IsZero() || r.WebhookState != GitWebhookRegistered || r.WebhookError != "" {
		t.Fatalf("r = %+v", r)
	}

	if err := db.DeleteGitSource(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if r, _ = db.GetGitSourceReliability(ctx, "web"); r.LastSeenHead != "" {
		t.Fatalf("bookkeeping survived the git source: %+v", r)
	}
}

func TestRepointGitSource_AllOrNothing(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	if err := db.SaveGitSource(ctx, GitSource{ServiceName: "web", RepoURL: "https://github.com/acme/shop", Branch: "master", BuildType: "dockerfile"}); err != nil {
		t.Fatal(err)
	}
	if err := db.NoteGitSourceHead(ctx, "web", "old", time.Now(), false); err != nil {
		t.Fatal(err)
	}
	if err := db.SetGitSourcePollResult(ctx, "web", time.Now(), "gone"); err != nil {
		t.Fatal(err)
	}
	stale, err := db.GetGitSource(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	// The connection write leaves updated_at alone, so the whole row is compared.
	if err := db.SetGitSourceConnection(ctx, "web", "gc_1"); err != nil {
		t.Fatal(err)
	}
	next := *stale
	next.RepoURL, next.Branch, next.ConnectionID = "https://github.com/acme-labs/shop", "main", "gc_2"
	if err := db.RepointGitSource(ctx, *stale, next, "new", time.Now()); !errors.Is(err, ErrGitSourceChanged) {
		t.Fatalf("stale repoint = %v, want ErrGitSourceChanged", err)
	}
	cur, _ := db.GetGitSource(ctx, "web")
	rel, _ := db.GetGitSourceReliability(ctx, "web")
	if cur.RepoURL != stale.RepoURL || cur.ConnectionID != "gc_1" || rel.LastSeenHead != "old" {
		t.Fatalf("a refused repoint wrote %+v, head %q", cur, rel.LastSeenHead)
	}
	if err := db.RepointGitSource(ctx, *cur, next, "new", time.Now()); err != nil {
		t.Fatal(err)
	}
	cur, _ = db.GetGitSource(ctx, "web")
	rel, _ = db.GetGitSourceReliability(ctx, "web")
	if cur.RepoURL != next.RepoURL || cur.Branch != "main" || cur.ConnectionID != "gc_2" || cur.BuildType != "dockerfile" || rel.LastSeenHead != "new" || rel.PollError != "" {
		t.Fatalf("after repoint = %+v, %+v", cur, rel)
	}
}
