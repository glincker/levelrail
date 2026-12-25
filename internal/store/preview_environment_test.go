package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func testPreviewEnvironment() PreviewEnvironment {
	return PreviewEnvironment{
		ID: "prev_test1", AppName: "web", PRNumber: 42, PreviewAppID: "web-pr-42",
		Branch: "feature-x", HeadSHA: "abc123", Domain: "pr-42.web.example.com",
		Status: PreviewStatusDeploying, CreatedAt: "2026-08-20T00:00:00Z", UpdatedAt: "2026-08-20T00:00:00Z",
	}
}

func TestSaveAndGetPreviewEnvironmentByAppAndPR(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	want := testPreviewEnvironment()

	if err := db.SavePreviewEnvironment(ctx, want); err != nil {
		t.Fatalf("SavePreviewEnvironment() error = %v", err)
	}

	got, err := db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 42)
	if err != nil {
		t.Fatalf("GetPreviewEnvironmentByAppAndPR() error = %v", err)
	}
	if *got != want {
		t.Errorf("GetPreviewEnvironmentByAppAndPR() = %+v, want %+v", *got, want)
	}
}

func TestGetPreviewEnvironmentByAppAndPR_NotFound(t *testing.T) {
	db := openTestDB(t)
	_, err := db.GetPreviewEnvironmentByAppAndPR(context.Background(), "web", 999)
	if !errors.Is(err, ErrPreviewEnvironmentNotFound) {
		t.Fatalf("GetPreviewEnvironmentByAppAndPR() error = %v, want ErrPreviewEnvironmentNotFound", err)
	}
}

func TestUpdatePreviewEnvironment(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seeded := testPreviewEnvironment()
	if err := db.SavePreviewEnvironment(ctx, seeded); err != nil {
		t.Fatalf("SavePreviewEnvironment() error = %v", err)
	}

	updated := seeded
	updated.HeadSHA = "def456"
	updated.Status = PreviewStatusActive
	updated.StatusReason = "domain conflict, deployed without a domain"
	updated.EnvironmentID = "preview-env-web"
	updated.UpdatedAt = "2026-08-21T00:00:00Z"

	if err := db.UpdatePreviewEnvironment(ctx, updated); err != nil {
		t.Fatalf("UpdatePreviewEnvironment() error = %v", err)
	}

	got, err := db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 42)
	if err != nil {
		t.Fatalf("GetPreviewEnvironmentByAppAndPR() error = %v", err)
	}
	if *got != updated {
		t.Errorf("GetPreviewEnvironmentByAppAndPR() = %+v, want %+v", *got, updated)
	}
}

func TestUpdatePreviewEnvironment_NotFound(t *testing.T) {
	db := openTestDB(t)
	err := db.UpdatePreviewEnvironment(context.Background(), testPreviewEnvironment())
	if !errors.Is(err, ErrPreviewEnvironmentNotFound) {
		t.Fatalf("UpdatePreviewEnvironment() error = %v, want ErrPreviewEnvironmentNotFound", err)
	}
}

func TestListPreviewEnvironmentsByApp(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	pr1 := testPreviewEnvironment()
	pr2 := testPreviewEnvironment()
	pr2.ID, pr2.PRNumber, pr2.PreviewAppID = "prev_test2", 7, "web-pr-7"
	other := testPreviewEnvironment()
	other.ID, other.AppName, other.PreviewAppID = "prev_test3", "api", "api-pr-42"

	for _, p := range []PreviewEnvironment{pr1, pr2, other} {
		if err := db.SavePreviewEnvironment(ctx, p); err != nil {
			t.Fatalf("SavePreviewEnvironment(%q) error = %v", p.ID, err)
		}
	}

	got, err := db.ListPreviewEnvironmentsByApp(ctx, "web")
	if err != nil {
		t.Fatalf("ListPreviewEnvironmentsByApp() error = %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("ListPreviewEnvironmentsByApp() returned %d rows, want 2", len(got))
	}
	// Newest (highest PR number) first.
	if got[0].PRNumber != 42 || got[1].PRNumber != 7 {
		t.Errorf("ListPreviewEnvironmentsByApp() order = [%d, %d], want [42, 7]", got[0].PRNumber, got[1].PRNumber)
	}
}

func TestDeletePreviewEnvironment(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seeded := testPreviewEnvironment()
	if err := db.SavePreviewEnvironment(ctx, seeded); err != nil {
		t.Fatalf("SavePreviewEnvironment() error = %v", err)
	}

	if err := db.DeletePreviewEnvironment(ctx, seeded.ID); err != nil {
		t.Fatalf("DeletePreviewEnvironment() error = %v", err)
	}

	_, err := db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 42)
	if !errors.Is(err, ErrPreviewEnvironmentNotFound) {
		t.Fatalf("GetPreviewEnvironmentByAppAndPR() after delete error = %v, want ErrPreviewEnvironmentNotFound", err)
	}
}

func TestDeletePreviewEnvironment_NotFound(t *testing.T) {
	db := openTestDB(t)
	err := db.DeletePreviewEnvironment(context.Background(), "prev_missing")
	if !errors.Is(err, ErrPreviewEnvironmentNotFound) {
		t.Fatalf("DeletePreviewEnvironment() error = %v, want ErrPreviewEnvironmentNotFound", err)
	}
}

func TestListStalePreviewEnvironments(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	stale := testPreviewEnvironment()
	stale.ID, stale.UpdatedAt = "prev_stale", "2020-01-01T00:00:00Z"
	fresh := testPreviewEnvironment()
	fresh.ID, fresh.PRNumber, fresh.PreviewAppID, fresh.UpdatedAt = "prev_fresh", 7, "web-pr-7", "2030-01-01T00:00:00Z"

	for _, p := range []PreviewEnvironment{stale, fresh} {
		if err := db.SavePreviewEnvironment(ctx, p); err != nil {
			t.Fatalf("SavePreviewEnvironment(%q) error = %v", p.ID, err)
		}
	}

	cutoff, err := time.Parse(time.RFC3339Nano, "2025-01-01T00:00:00Z")
	if err != nil {
		t.Fatalf("time.Parse() error = %v", err)
	}

	got, err := db.ListStalePreviewEnvironments(ctx, cutoff)
	if err != nil {
		t.Fatalf("ListStalePreviewEnvironments() error = %v", err)
	}
	if len(got) != 1 || got[0].ID != stale.ID {
		t.Fatalf("ListStalePreviewEnvironments() = %+v, want only %q", got, stale.ID)
	}
}

func TestNewPreviewEnvironmentID_Unique(t *testing.T) {
	a, err := NewPreviewEnvironmentID()
	if err != nil {
		t.Fatalf("NewPreviewEnvironmentID() error = %v", err)
	}
	b, err := NewPreviewEnvironmentID()
	if err != nil {
		t.Fatalf("NewPreviewEnvironmentID() error = %v", err)
	}
	if a == b {
		t.Errorf("NewPreviewEnvironmentID() returned the same ID twice: %q", a)
	}
}

func TestSetGitSourcePreviewEnabled(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveGitSource(ctx, GitSource{ServiceName: "web", RepoURL: "https://example.com/web.git", Branch: "main", BuildType: "dockerfile"}); err != nil {
		t.Fatalf("SaveGitSource() error = %v", err)
	}

	got, err := db.GetGitSource(ctx, "web")
	if err != nil {
		t.Fatalf("GetGitSource() error = %v", err)
	}
	if got.PreviewEnabled {
		t.Fatalf("GetGitSource().PreviewEnabled = true, want false by default")
	}

	if err := db.SetGitSourcePreviewEnabled(ctx, "web", true); err != nil {
		t.Fatalf("SetGitSourcePreviewEnabled() error = %v", err)
	}

	got, err = db.GetGitSource(ctx, "web")
	if err != nil {
		t.Fatalf("GetGitSource() error = %v", err)
	}
	if !got.PreviewEnabled {
		t.Errorf("GetGitSource().PreviewEnabled = false, want true after SetGitSourcePreviewEnabled")
	}

	// An unrelated SaveGitSource edit (a normal connect-form re-save)
	// must never silently flip this back off, the same "ordinary edit
	// can't move it" invariant every other dedicated-setter field in
	// this package already guarantees.
	if err := db.SaveGitSource(ctx, GitSource{ServiceName: "web", RepoURL: "https://example.com/web2.git", Branch: "main", BuildType: "dockerfile"}); err != nil {
		t.Fatalf("SaveGitSource() re-save error = %v", err)
	}
	got, err = db.GetGitSource(ctx, "web")
	if err != nil {
		t.Fatalf("GetGitSource() error = %v", err)
	}
	if !got.PreviewEnabled {
		t.Errorf("GetGitSource().PreviewEnabled = false after an unrelated SaveGitSource, want it to survive unchanged")
	}
}

func TestSetGitSourcePreviewEnabled_NotFound(t *testing.T) {
	db := openTestDB(t)
	err := db.SetGitSourcePreviewEnabled(context.Background(), "missing", true)
	if !errors.Is(err, ErrGitSourceNotFound) {
		t.Fatalf("SetGitSourcePreviewEnabled() error = %v, want ErrGitSourceNotFound", err)
	}
}

func TestSetGitSourcePostPRComments(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveGitSource(ctx, GitSource{ServiceName: "web", RepoURL: "https://example.com/web.git", Branch: "main", BuildType: "dockerfile"}); err != nil {
		t.Fatalf("SaveGitSource() error = %v", err)
	}

	got, err := db.GetGitSource(ctx, "web")
	if err != nil {
		t.Fatalf("GetGitSource() error = %v", err)
	}
	if got.PostPRComments {
		t.Fatalf("GetGitSource().PostPRComments = true, want false by default")
	}

	if err := db.SetGitSourcePostPRComments(ctx, "web", true); err != nil {
		t.Fatalf("SetGitSourcePostPRComments() error = %v", err)
	}

	got, err = db.GetGitSource(ctx, "web")
	if err != nil {
		t.Fatalf("GetGitSource() error = %v", err)
	}
	if !got.PostPRComments {
		t.Errorf("GetGitSource().PostPRComments = false, want true after SetGitSourcePostPRComments")
	}
	// SetGitSourcePostPRComments must never move PreviewEnabled, and vice
	// versa: the two toggles are independent (GitSource.PostPRComments's
	// own doc comment).
	if got.PreviewEnabled {
		t.Errorf("GetGitSource().PreviewEnabled = true, want it untouched by SetGitSourcePostPRComments")
	}

	if err := db.SetGitSourcePreviewEnabled(ctx, "web", true); err != nil {
		t.Fatalf("SetGitSourcePreviewEnabled() error = %v", err)
	}
	got, err = db.GetGitSource(ctx, "web")
	if err != nil {
		t.Fatalf("GetGitSource() error = %v", err)
	}
	if !got.PostPRComments {
		t.Errorf("GetGitSource().PostPRComments = false after SetGitSourcePreviewEnabled, want it untouched")
	}
}

func TestSetGitSourcePostPRComments_NotFound(t *testing.T) {
	db := openTestDB(t)
	err := db.SetGitSourcePostPRComments(context.Background(), "missing", true)
	if !errors.Is(err, ErrGitSourceNotFound) {
		t.Fatalf("SetGitSourcePostPRComments() error = %v, want ErrGitSourceNotFound", err)
	}
}

// TestSetGitSourcePreviewEnabled_DBError proves setGitSourceBoolColumn
// (SetGitSourcePreviewEnabled/SetGitSourcePostPRComments's shared
// implementation) wraps a real database error with the column and
// service name rather than swallowing it, by closing the underlying
// *sql.DB out from under the call so ExecContext itself fails.
func TestSetGitSourcePreviewEnabled_DBError(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveGitSource(ctx, GitSource{ServiceName: "web", RepoURL: "https://example.com/web.git", Branch: "main", BuildType: "dockerfile"}); err != nil {
		t.Fatalf("SaveGitSource() error = %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}

	err := db.SetGitSourcePreviewEnabled(ctx, "web", true)
	if err == nil {
		t.Fatal("SetGitSourcePreviewEnabled() error = nil, want an error once the DB is closed")
	}
	if !strings.Contains(err.Error(), "preview_enabled") {
		t.Errorf("SetGitSourcePreviewEnabled() error = %q, want it to name the column", err)
	}
}

// The revoke and the delete commit together, so no link can be saved between them.
func TestDeletePreviewEnvironment_RevokesLinksAtomically(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	p := testPreviewEnvironment()
	if err := db.SavePreviewEnvironment(ctx, p); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := db.CreateGuestLink(ctx, GuestLink{ID: "gl_1", App: p.PreviewAppID, TokenHash: "h", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	live := func() bool {
		t.Helper()
		l, ok, err := db.GetGuestLinkByToken(ctx, "h")
		if err != nil || !ok {
			t.Fatalf("get link = %v, %v", ok, err)
		}
		return l.Live(now)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER block_delete BEFORE DELETE ON preview_environments BEGIN SELECT RAISE(ABORT, 'blocked'); END`); err != nil {
		t.Fatal(err)
	}
	if err := db.DeletePreviewEnvironment(ctx, p.ID); err == nil || !live() {
		t.Errorf("blocked delete: err = %v, link live = %v, want an error and an untouched link", err, live())
	}
	if _, err := db.ExecContext(ctx, `DROP TRIGGER block_delete`); err != nil {
		t.Fatal(err)
	}
	if err := db.DeletePreviewEnvironment(ctx, p.ID); err != nil || live() {
		t.Errorf("delete: err = %v, link live = %v, want the link revoked", err, live())
	}
}
