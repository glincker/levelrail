package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// countingAttempts counts unbounded history reads and rows the paged read returned.
type countingAttempts struct {
	*store.DB
	full atomic.Int64
	rows atomic.Int64
}

func (c *countingAttempts) ListDeployAttempts(ctx context.Context, name string) ([]store.DeployAttempt, error) {
	c.full.Add(1)
	return c.DB.ListDeployAttempts(ctx, name)
}

func (c *countingAttempts) ListDeployAttemptsPage(ctx context.Context, name string, after *store.DeployAttemptKey, limit int) ([]store.DeployAttempt, error) {
	got, err := c.DB.ListDeployAttemptsPage(ctx, name, after, limit)
	c.rows.Add(int64(len(got)))
	return got, err
}

func seedDeployHistory(t *testing.T, db *store.DB, app string, n int) {
	t.Helper()
	base := time.Now().UTC().Add(-time.Duration(n) * time.Minute).Truncate(time.Millisecond)
	for i := 0; i < n; i++ {
		a := store.DeployAttempt{
			ID: fmt.Sprintf("dep_%04d", i), ServiceName: app, Image: fmt.Sprintf("img:%d", i%7),
			Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusSucceeded,
			StartedAt: base.Add(time.Duration(i) * time.Minute), Branch: "main",
		}
		switch {
		case i%9 == 0:
			a.Status = store.DeployAttemptStatusFailed
			a.Branch = "dev"
		case i == n-2:
			a.Status = store.DeployAttemptStatusQueued
			q := a.StartedAt
			a.QueuedAt = &q
		case i%11 == 0 && i > 0:
			a.RerunOf = fmt.Sprintf("dep_%04d", i-1)
		}
		if err := db.SaveDeployAttempt(context.Background(), a); err != nil {
			t.Fatal(err)
		}
	}
}

func getAttemptPage(t *testing.T, rt *Router, cookie *http.Cookie, path string) (*httptest.ResponseRecorder, []deployAttemptResource) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, path, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d: %s", path, rec.Code, rec.Body.String())
	}
	var out []deployAttemptResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	return rec, out
}

func TestDeployHistoryReadsStayBounded(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	seedDeployHistory(t, db, "web", 500)
	counter := &countingAttempts{DB: db}
	rt.deployAttempts = counter

	rec, first := getAttemptPage(t, rt, cookie, "/api/v1/apps/web/deploy-attempts")
	if len(first) != defaultDeployHistoryPageSize || rec.Header().Get(nextCursorHeader) == "" {
		t.Fatalf("first page = %d rows, cursor %q", len(first), rec.Header().Get(nextCursorHeader))
	}
	if got := counter.rows.Load(); got > int64(defaultDeployHistoryPageSize+1) {
		t.Fatalf("store returned %d rows for one page", got)
	}
	for _, p := range []string{"/api/v1/apps/web/status", "/api/v1/apps/web/timeline", "/api/v1/apps/web/deploys"} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, p, ""))
		if rec.Code >= 500 {
			t.Fatalf("GET %s = %d", p, rec.Code)
		}
	}
	if n := counter.full.Load(); n != 0 {
		t.Fatalf("status, timeline and the list read the whole history %d times", n)
	}
}

// Pages joined must equal the full history presented the old way, label for label.
func TestDeployHistoryPagesMatchFullHistory(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	seedDeployHistory(t, db, "web", 120)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/web/deploy-attempts", nil)
	full, err := rt.deployAttemptHistory(req, "web", "img:1")
	if err != nil {
		t.Fatal(err)
	}
	want, _ := json.Marshal(full)

	var all []deployAttemptResource
	cursor := ""
	for i := 0; i < 30; i++ {
		path := "/api/v1/apps/web/deploy-attempts?limit=17"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		rec, page := getAttemptPage(t, rt, cookie, path)
		all = append(all, page...)
		if cursor = rec.Header().Get(nextCursorHeader); cursor == "" {
			break
		}
	}
	got, _ := json.Marshal(all)
	if string(got) != string(want) {
		t.Fatalf("paged history differs from the full history\npaged: %.400s\nfull:  %.400s", got, want)
	}

	// A filter finds rows beyond the first chunk and matches filtering the full list.
	_, failed := getAttemptPage(t, rt, cookie, "/api/v1/apps/web/deploy-attempts?status=failed&limit=200")
	var wantFailed int
	for _, a := range full {
		if a.Status == store.DeployAttemptStatusFailed {
			wantFailed++
		}
	}
	if len(failed) != wantFailed {
		t.Fatalf("status filter returned %d rows, full history has %d", len(failed), wantFailed)
	}
}

func TestDeployAttemptsPageTenantScope(t *testing.T) {
	f := newTeamFixture(t)
	seedDeployHistory(t, f.db, appB, 40)
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodGet, "/api/v1/apps/"+appB+"/deploy-attempts?limit=5", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("another team's history = %d, want 404", rec.Code)
	}
	if rec.Header().Get(nextCursorHeader) != "" {
		t.Fatal("a refused read must not carry a cursor")
	}
	bad := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(bad, authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodGet, "/api/v1/apps/"+appA+"/deploy-attempts?cursor=nope", ""))
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("invalid cursor = %d, want 400", bad.Code)
	}
}

// The bounded timeline window labels rollbacks like the full history does.
func TestTimelineWindowMatchesFullHistory(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	seedDeployHistory(t, db, "web", 60)
	all, err := db.ListDeployAttempts(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	want := attemptTimelineItems(all)
	for _, size := range []int{1, 5, 20, 59} {
		got, err := rt.timelineAttemptItems(ctx, "web", nil, size)
		if err != nil {
			t.Fatal(err)
		}
		for i, it := range got {
			if it.ID != want[i].ID || it.Kind != want[i].Kind {
				t.Fatalf("size %d item %d = %s/%s, want %s/%s", size, i, it.ID, it.Kind, want[i].ID, want[i].Kind)
			}
		}
	}
}
