package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/release"
	"github.com/glincker/levelrail/internal/store"
)

// walkPages calls h with a ceiling of 2 and follows offset to the end, returning the
// total the header reported and every body seen.
func walkPages(t *testing.T, h http.HandlerFunc, path string, vals map[string]string, ceiling int) (string, []string) {
	t.Helper()
	var bodies []string
	total := ""
	for offset := 0; ; {
		req := httptest.NewRequest(http.MethodGet, path+"?offset="+strconv.Itoa(offset), nil)
		req = req.WithContext(context.WithValue(req.Context(), listCeilingKey{}, ceiling))
		for k, v := range vals {
			req.SetPathValue(k, v)
		}
		rec := httptest.NewRecorder()
		h(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		total = rec.Header().Get("X-Total-Count")
		bodies = append(bodies, rec.Body.String())
		n, _ := strconv.Atoi(total)
		got := strings.Count(rec.Body.String(), `"id":`)
		if got == 0 || got > ceiling {
			t.Fatalf("page rows = %d, want 1..%d (body %s)", got, ceiling, rec.Body.String())
		}
		offset += got
		if offset >= n {
			return total, bodies
		}
	}
}

func TestPredeploySnapshotsPageToEnd(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	seedApp(t, db, "web")
	for i := range 5 {
		if err := db.SavePredeploySnapshot(context.Background(), store.PredeploySnapshot{
			ID: fmt.Sprintf("pds_%d", i), App: "web", DatabaseName: "db", Engine: "postgres", Status: "ok",
			CreatedAt: fmt.Sprintf("2026-08-14T00:0%d:00Z", i),
		}); err != nil {
			t.Fatal(err)
		}
	}
	total, pages := walkPages(t, rt.handleListPredeploySnapshots, "/api/v1/apps/web/predeploy-snapshots", map[string]string{"name": "web"}, 2)
	if total != "5" || len(pages) != 3 {
		t.Fatalf("total %q pages %d, want 5 and 3", total, len(pages))
	}
}

func TestProbeAttemptsPageToEnd(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, inspectResolver{})
	ctx := context.Background()
	base := time.Now().UTC().Truncate(time.Millisecond)
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "dep_1", ServiceName: "web", Image: "img:v1", Status: store.DeployAttemptStatusRunning, StartedAt: base}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishDeployAttempt(ctx, "dep_1", store.DeployAttemptStatusSucceeded, base.Add(time.Second), ""); err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		if err := db.RecordProbeAttempt(ctx, store.ProbeAttempt{ServiceName: "web", Image: "img:v1", Target: "10.0.0.5:3000", Success: true, StatusCode: 200, ProbedAt: base.Add(time.Duration(i+1) * 10 * time.Millisecond)}); err != nil {
			t.Fatal(err)
		}
	}
	// The read gate needs a real session, so this route walks with an explicit limit.
	seen := 0
	for offset := 0; offset < 5; offset += 2 {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, fmt.Sprintf("/api/v1/apps/web/deploys/dep_1/probes?limit=2&offset=%d", offset), ""))
		if rec.Code != http.StatusOK || rec.Header().Get("X-Total-Count") != "5" {
			t.Fatalf("status %d total %q body %s", rec.Code, rec.Header().Get("X-Total-Count"), rec.Body.String())
		}
		seen += strings.Count(rec.Body.String(), `"id":`)
	}
	if seen != 5 {
		t.Fatalf("walked %d rows, want 5", seen)
	}
}

func TestStaticSiteDeploysPageToEnd(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, inspectResolver{})
	rt.staticRootDir = t.TempDir()
	ctx := context.Background()
	if err := db.SaveStaticSite(ctx, store.StaticSite{Name: "web", Domains: []string{"web.example.com"}, RootDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: fmt.Sprintf("dep_%d", i), ServiceName: "web", Image: "web:v1", Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now().Add(time.Duration(i) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	total, pages := walkPages(t, rt.handleListStaticSiteDeploys, "/api/v1/static-sites/web/deploys", map[string]string{"name": "web"}, 2)
	if total != "5" || len(pages) != 3 {
		t.Fatalf("total %q pages %d, want 5 and 3", total, len(pages))
	}
}

// Retention reads candidates apart from the page, so retained deploys on later pages keep Live and Promotable.
func TestStaticSiteDeploysRetainedOnLaterPages(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, inspectResolver{})
	rt.staticRootDir = t.TempDir()
	t.Setenv("APP_PAGES_KEEP_DEPLOYS", "3")
	ctx := context.Background()
	svcDir := filepath.Join(t.TempDir(), "web")
	// Only the three oldest deploys still have files, so the candidate loop needs a second batch.
	for i := range 3 {
		if err := os.MkdirAll(filepath.Join(svcDir, fmt.Sprintf("sha%d", i)), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveStaticSite(ctx, store.StaticSite{Name: "web", Domains: []string{"web.example.com"}, RootDir: filepath.Join(svcDir, "sha0")}); err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-time.Hour)
	for i := range 6 {
		id := fmt.Sprintf("dep_%d", i)
		if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: id, ServiceName: "web", Image: "web:v1", CommitSHA: fmt.Sprintf("sha%d", i), Status: store.DeployAttemptStatusSucceeded, StartedAt: base.Add(time.Duration(i) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetDeployAttemptDigest(ctx, id, "sha256:"+strings.Repeat(string(rune('a'+i)), 64), store.DigestReasonStaticTree); err != nil {
			t.Fatal(err)
		}
	}
	total, pages := walkPages(t, rt.handleListStaticSiteDeploys, "/api/v1/static-sites/web/deploys", map[string]string{"name": "web"}, 2)
	if total != "6" || len(pages) != 3 {
		t.Fatalf("total %q pages %d, want 6 and 3", total, len(pages))
	}
	if strings.Contains(pages[0], `"promotable":true`) || !strings.Contains(pages[1], `"id":"dep_2"`) || !strings.Contains(pages[1], `"promotable":true`) {
		t.Fatalf("retained deploy on page 2 lost promotable: %v", pages)
	}
	if !strings.Contains(pages[2], `"live":true`) || !strings.Contains(pages[2], `"promotable":true`) {
		t.Fatalf("page 3 want one live and one promotable deploy: %s", pages[2])
	}
}

func TestAppReleasesPageToEnd(t *testing.T) {
	rt, db := newTestRouter(t)
	seedApp(t, db, "web")
	release.Install(db, release.ModeShadow, nil)
	t.Setenv(release.EnvBindings, "shadow")
	ctx := context.Background()
	for i := range 5 {
		id := fmt.Sprintf("a%d", i)
		if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: id, ServiceName: "web", Image: "reg.example/web:v1", Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusRunning, StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetDeployAttemptDigest(ctx, id, "sha256:"+strings.Repeat(string(rune('a'+i)), 64), store.DigestReasonStaticTree); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishDeployAttempt(ctx, id, store.DeployAttemptStatusSucceeded, time.Now(), ""); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
	}
	total, pages := walkPages(t, rt.handleListAppReleases, "/api/v1/apps/web/releases", map[string]string{"name": "web"}, 2)
	if total != "5" || len(pages) != 3 {
		t.Fatalf("total %q pages %d, want 5 and 3", total, len(pages))
	}
	// Every release keeps its binding reason, also on pages past the newest window.
	for i, p := range pages {
		if strings.Count(p, `"source_reason":""`) != 0 || strings.Count(p, `"source_reason":`) != strings.Count(p, `"image_ref":`) {
			t.Fatalf("page %d lost a release reason: %s", i, p)
		}
	}
}

func TestSecretLeaksPageToEnd(t *testing.T) {
	rt, db := newTestRouter(t)
	seedApp(t, db, "web")
	now := time.Now()
	for i := range 5 {
		if _, _, err := db.RecordSecretLeak(context.Background(), store.SecretLeak{App: "web", Kind: store.SecretLeakKindSecret, Name: fmt.Sprintf("KEY_%d", i), Count: 1, FirstSeen: now, LastSeen: now}, time.Hour, now); err != nil {
			t.Fatal(err)
		}
	}
	total, pages := walkPages(t, rt.handleListSecretLeaks, "/api/v1/apps/web/secret-leaks", map[string]string{"name": "web"}, 2)
	if total != "5" || len(pages) != 3 {
		t.Fatalf("total %q pages %d, want 5 and 3", total, len(pages))
	}
}

func TestDeployApprovalsListKeepsShapeUnderCap(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/deploy-approvals?status=all", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"approvals"`) || rec.Header().Get("X-Total-Count") != "0" {
		t.Fatalf("approvals list = %d %q total %q", rec.Code, rec.Body.String(), rec.Header().Get("X-Total-Count"))
	}
}
