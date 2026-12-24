package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/store"
)

func sweepCount(t *testing.T, rt *Router) int {
	t.Helper()
	n, err := rt.SweepStalePreviewEnvironments(context.Background())
	if err != nil {
		t.Fatalf("SweepStalePreviewEnvironments() error = %v", err)
	}
	return n
}

func listedPreviews(t *testing.T, rt *Router, db *store.DB) []previewEnvironmentResource {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/apps/web/previews", ""))
	var got []previewEnvironmentResource
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode previews: %v", err)
	}
	return got
}

func TestPreviewCleanup_FailedStepIsReportedAndRetriedBySweep(t *testing.T) {
	rt, db, secret, _ := setUpPreviewApp(t)
	openPR(t, rt, secret, 1)
	healthy := rt.appGroups
	rt.appGroups = appDeleteFails{healthy}
	if rec := sendPullRequestWebhook(rt, secret, githubPullRequestBody("closed", 1, "sha1", "main")); rec.Code != http.StatusMultiStatus {
		t.Fatalf("close: status = %d, want 207", rec.Code)
	}

	if n := sweepCount(t, rt); n != 0 {
		t.Fatalf("swept = %d while a step still fails, want 0", n)
	}
	got := listedPreviews(t, rt, db)
	if len(got) != 1 || got[0].State != previewStateRemovalFailed || !strings.Contains(got[0].StatusReason, "web-pr-1") || got[0].ExpiresAt != "" {
		t.Fatalf("previews = %+v, want one removal_failed naming what is left", got)
	}

	rt.appGroups = healthy
	if n := sweepCount(t, rt); n != 1 {
		t.Fatalf("swept = %d after the cause is gone, want 1", n)
	}
	if left := previewPRs(t, rt); len(left) != 0 {
		t.Fatalf("previews left = %v", left)
	}
}

func TestPreviewCleanup_SweepFinishesInterruptedAndOlderFailedTeardowns(t *testing.T) {
	for name, state := range map[string][2]string{
		"interrupted":     {store.PreviewStatusRemoving, ""},
		"before removing": {store.PreviewStatusFailed, previewTeardownLeft + "1 resource(s) undeleted: web-pr-1"},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, secret, _ := setUpPreviewApp(t)
			ctx := context.Background()
			openPR(t, rt, secret, 1)
			row, err := db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 1)
			if err != nil {
				t.Fatal(err)
			}
			row.Status, row.StatusReason = state[0], state[1]
			if err := db.UpdatePreviewEnvironment(ctx, *row); err != nil {
				t.Fatal(err)
			}

			if n := sweepCount(t, rt); n != 1 {
				t.Fatalf("swept = %d, want 1", n)
			}
			if _, err := db.GetDesiredService(ctx, "web-pr-1"); !errors.Is(err, store.ErrServiceNotFound) {
				t.Errorf("preview service error = %v, want it gone", err)
			}
			if _, err := db.GetDesiredService(ctx, "web"); err != nil {
				t.Errorf("the app itself was touched: %v", err)
			}
		})
	}
}

func TestPreviewCleanup_NormalAppWithAPreviewNameIsKept(t *testing.T) {
	rt, db, secret, _ := setUpPreviewApp(t)
	ctx := context.Background()
	const name = "web-pr-5"
	seedApp(t, db, name)
	seedApp(t, db, name+"0")

	if rec := openPR(t, rt, secret, 5); rec.Code != http.StatusConflict {
		t.Errorf("open over a normal app: status = %d, want 409", rec.Code)
	}
	if err := db.SaveApp(ctx, store.App{ID: name, Name: name, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceApp(ctx, name, name); err != nil {
		t.Fatal(err)
	}
	// A row from before the check above can still carry the name.
	seedPreviewRow(t, db, "p5", "web", 5, store.PreviewStatusRemoving, time.Now())

	if n := sweepCount(t, rt); n != 1 {
		t.Fatalf("swept = %d, want 1", n)
	}
	for _, n := range []string{name, name + "0"} {
		if _, err := db.GetDesiredService(ctx, n); err != nil {
			t.Errorf("normal app %q was removed: %v", n, err)
		}
	}
}

func TestPreviewCleanup_SecondRemoveIsHarmless(t *testing.T) {
	rt, db, secret, _ := setUpPreviewApp(t)
	ctx := context.Background()
	openPR(t, rt, secret, 1)
	row, err := db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 1)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if status, msg := rt.teardownPreviewRecord(ctx, *row); status != http.StatusOK {
			t.Fatalf("teardown: status = %d, %s", status, msg)
		}
	}
	if _, err := db.GetDesiredService(ctx, "web"); err != nil {
		t.Errorf("the app itself was touched: %v", err)
	}
}

type previewPullClient struct {
	*fakeGitHubAppClient
	pr  githubapp.PullRequest
	err error
	// onCall runs on every lookup.
	onCall func(number int)
}

func (c previewPullClient) GetPullRequest(_ context.Context, _, _, _, _ string, number int) (githubapp.PullRequest, error) {
	if c.onCall != nil {
		c.onCall(number)
	}
	return c.pr, c.err
}

func TestPreviewCleanup_SweepRemovesOnlyPreviewsOfClosedPullRequests(t *testing.T) {
	for name, tc := range map[string]struct {
		pr   githubapp.PullRequest
		err  error
		gone bool
	}{
		"closed":          {pr: githubapp.PullRequest{Number: 1, State: "closed", HeadRef: "feature-x", HeadRepoFullName: "org/web"}, gone: true},
		"open":            {pr: githubapp.PullRequest{Number: 1, State: "open", HeadRef: "feature-x", HeadRepoFullName: "org/web"}},
		"another branch":  {pr: githubapp.PullRequest{Number: 1, State: "closed", HeadRef: "other", HeadRepoFullName: "org/web"}},
		"another repo":    {pr: githubapp.PullRequest{Number: 1, State: "closed", HeadRef: "feature-x", HeadRepoFullName: "org/else"}},
		"lookup failed":   {err: errors.New("git host is down")},
		"no state at all": {pr: githubapp.PullRequest{Number: 1, HeadRef: "feature-x"}},
	} {
		t.Run(name, func(t *testing.T) {
			rt, secret, _, fake := setUpPreviewAppWithGitHubNotifications(t, false)
			openPR(t, rt, secret, 1)
			rt.githubAppClient = previewPullClient{fakeGitHubAppClient: fake, pr: tc.pr, err: tc.err}
			sweepCount(t, rt)
			if gone := len(previewPRs(t, rt)) == 0; gone != tc.gone {
				t.Errorf("preview gone = %v, want %v", gone, tc.gone)
			}
			if audited := sweepRemovalAudited(t, rt); audited != tc.gone {
				t.Errorf("removal audited = %v, want %v", audited, tc.gone)
			}
		})
	}
}

func TestPreviewMailURL_OnlyForReadersOfARealInbox(t *testing.T) {
	const name = "web-pr-1-" + previewMailKey
	inbox := store.DesiredService{Name: name, Domains: []string{"mail-web-pr-1.example.com"}, Labels: map[string]string{previewMailLabel: "true"}}
	noHost, unlabelled := inbox, inbox
	noHost.Domains, unlabelled.Labels = nil, nil
	all := func(string) bool { return true }
	for label, tc := range map[string]struct {
		svc     store.DesiredService
		canRead func(string) bool
		want    string
	}{
		"reader":          {inbox, all, "/apps/" + name},
		"no read access":  {inbox, func(app string) bool { return app == "web" }, ""},
		"no address":      {noHost, all, ""},
		"not our catcher": {unlabelled, all, ""},
	} {
		if got := previewMailURLFor([]store.DesiredService{{Name: "web-pr-1"}, tc.svc}, tc.canRead); got != tc.want {
			t.Errorf("%s: mail url = %q, want %q", label, got, tc.want)
		}
	}
}

func TestPreviewState_LiveStates(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx, now := context.Background(), time.Now()
	seedApp(t, db, "web-pr-1")
	seedApp(t, db, "web-pr-2")
	if err := db.SetAppSleepIdle(ctx, "web-pr-1", 5, now); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppSleeping(ctx, "web-pr-1", true, now); err != nil {
		t.Fatal(err)
	}
	mail := store.DesiredService{Name: "m", Labels: map[string]string{previewMailLabel: "true"}}
	svc := func(name string, suspended bool) []store.DesiredService {
		return []store.DesiredService{{Name: name, Suspended: suspended}, mail}
	}
	active := store.PreviewEnvironment{Status: store.PreviewStatusActive}
	for want, got := range map[string]string{
		previewStateRunning:    rt.previewState(ctx, active, "", svc("web-pr-2", false), true, false),
		previewStateNotRunning: rt.previewState(ctx, active, previewNotRunningMessage, svc("web-pr-2", false), true, false),
		previewStateAsleep:     rt.previewState(ctx, active, "", svc("web-pr-1", true), true, false),
		previewStateStopped:    rt.previewState(ctx, active, "", svc("web-pr-2", true), true, false),
		previewStateExpiring:   rt.previewState(ctx, active, "", svc("web-pr-1", true), true, true),
		"":                     rt.previewState(ctx, active, "", nil, false, false),
	} {
		if got != want {
			t.Errorf("state = %q, want %q", got, want)
		}
	}
}

func TestBranchDeploys_DatabasesUnknown(t *testing.T) {
	rt, db, _, _ := setUpPreviewApp(t)
	ctx := context.Background()
	id, err := store.NewBranchDeployID()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if err := db.SaveBranchDeploy(ctx, store.BranchDeploy{ID: id, AppName: "web", Branch: "dev", Slug: "dev", DeployAppID: "web-br-dev", Status: store.BranchDeployActive, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	unknown := func() bool {
		out, status, msg := rt.branchDeploysResponseFor(httptest.NewRequest(http.MethodGet, "/", nil), "web")
		if status != 0 || len(out.Deploys) != 1 {
			t.Fatalf("branch deploys = %+v, %d %s", out, status, msg)
		}
		return out.Deploys[0].DatabasesUnknown
	}
	if unknown() {
		t.Fatal("databases_unknown is set although the read worked")
	}
	if _, err := db.ExecContext(ctx, "DROP TABLE branch_deploy_databases"); err != nil {
		t.Fatal(err)
	}
	if !unknown() {
		t.Fatal("databases_unknown is not set after a failed read")
	}
}

func sweepRemovalAudited(t *testing.T, rt *Router) bool {
	t.Helper()
	entries, err := previewDB(t, rt).ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Action == "preview.sweep.removed" && e.ActorType == auditActorSystem {
			return true
		}
	}
	return false
}

func TestPreviewSweep_LookupErrorSkipsTheHost(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want int
	}{
		"host down":            {errors.New("git host is down"), 1},
		"pull request missing": {&gitprovider.APIError{StatusCode: http.StatusNotFound}, 3},
	} {
		t.Run(name, func(t *testing.T) {
			rt, secret, _, fake := setUpPreviewAppWithGitHubNotifications(t, false)
			for n := 1; n <= 3; n++ {
				openPR(t, rt, secret, n)
			}
			calls := 0
			rt.githubAppClient = previewPullClient{fakeGitHubAppClient: fake, err: tc.err, onCall: func(int) { calls++ }}
			sweepCount(t, rt)
			if calls != tc.want || len(previewPRs(t, rt)) != 3 {
				t.Errorf("lookups = %d, previews = %v, want %d lookups and all 3 kept", calls, previewPRs(t, rt), tc.want)
			}
		})
	}
}

func TestPreviewSweep_CappedLookupsGoOnNextSweep(t *testing.T) {
	rt, secret, _, fake := setUpPreviewAppWithGitHubNotifications(t, false)
	for n := 1; n <= 3; n++ {
		openPR(t, rt, secret, n)
	}
	asked := map[int]bool{}
	// One call mints the token, so two are left for lookups.
	rt.previewLimits = PreviewLimits{MaxTotal: 3}
	rt.githubAppClient = previewPullClient{fakeGitHubAppClient: fake, onCall: func(n int) { asked[n] = true }}
	sweepCount(t, rt)
	if len(asked) != 2 {
		t.Fatalf("asked about %v, want 2 previews", asked)
	}
	sweepCount(t, rt)
	if len(asked) != 3 {
		t.Errorf("asked about %v after two sweeps, want all 3", asked)
	}
}

func TestPreviewPullClosed_WhichErrorsMarkTheHostDown(t *testing.T) {
	refused := &gitprovider.APIError{StatusCode: http.StatusForbidden}
	p := store.PreviewEnvironment{ID: "p1", AppName: "web", PRNumber: 1, Branch: "feature-x", Status: store.PreviewStatusActive}
	for name, tc := range map[string]struct {
		mintErr, pullErr error
		down, usable     bool
	}{
		"pull refused":         {pullErr: refused},
		"pull rate limited":    {pullErr: &gitprovider.APIError{StatusCode: http.StatusForbidden, RateLimited: true}, down: true, usable: true},
		"pull server error":    {pullErr: &gitprovider.APIError{StatusCode: http.StatusBadGateway}, down: true, usable: true},
		"pull network error":   {pullErr: errors.New("timeout"), down: true, usable: true},
		"pull request missing": {pullErr: &gitprovider.APIError{StatusCode: http.StatusNotFound}, usable: true},
		"mint refused":         {mintErr: refused},
		"mint network error":   {mintErr: errors.New("timeout"), down: true},
	} {
		t.Run(name, func(t *testing.T) {
			rt, _, _, fake := setUpPreviewAppWithGitHubNotifications(t, false)
			fake.mintErr = tc.mintErr
			rt.githubAppClient = previewPullClient{fakeGitHubAppClient: fake, err: tc.pullErr}
			l := newPreviewPullLookups(5)
			if rt.previewPullClosed(context.Background(), l, p) {
				t.Fatal("an error was read as closed")
			}
			if l.down["github.com"] != tc.down || (l.apps["web"].pull != nil) != tc.usable {
				t.Errorf("down = %v, app usable = %v, want %v and %v", l.down, l.apps["web"].pull != nil, tc.down, tc.usable)
			}
			if tc.mintErr != nil && l.left != 4 {
				t.Errorf("calls left = %d, want the failed mint counted", l.left)
			}
		})
	}
}

func TestPreviewPullClosed_NoMintForAHostThatIsDown(t *testing.T) {
	rt, _, _, fake := setUpPreviewAppWithGitHubNotifications(t, false)
	fake.gotInstallID = 0
	l := newPreviewPullLookups(0)
	l.down["github.com"] = true
	p := store.PreviewEnvironment{ID: "p1", AppName: "web", PRNumber: 1, Branch: "feature-x", Status: store.PreviewStatusActive}
	if rt.previewPullClosed(context.Background(), l, p) || fake.gotInstallID != 0 {
		t.Errorf("a token was minted for installation %d although the host is down", fake.gotInstallID)
	}
}

func TestPreviewSweep_ReopenedDuringLookupIsKept(t *testing.T) {
	rt, secret, _, fake := setUpPreviewAppWithGitHubNotifications(t, false)
	db, ctx := previewDB(t, rt), context.Background()
	openPR(t, rt, secret, 1)
	rt.githubAppClient = previewPullClient{
		fakeGitHubAppClient: fake,
		pr:                  githubapp.PullRequest{Number: 1, State: "closed", HeadRef: "feature-x", HeadRepoFullName: "org/web"},
		onCall: func(int) {
			row, err := db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 1)
			if err != nil {
				t.Error(err)
				return
			}
			row.UpdatedAt = time.Now().Add(time.Second).UTC().Format(time.RFC3339Nano)
			if err := db.UpdatePreviewEnvironment(ctx, *row); err != nil {
				t.Error(err)
			}
		},
	}
	if n := sweepCount(t, rt); n != 0 || len(previewPRs(t, rt)) != 1 {
		t.Errorf("swept = %d, previews = %v, want the reopened preview kept", n, previewPRs(t, rt))
	}
}

// savesThenFailsBuilder saves the service and then fails, like a deploy that dies before the app row.
type savesThenFailsBuilder struct{ *sequencedBuilder }

func (b savesThenFailsBuilder) Deploy(ctx context.Context, req deploy.Request, progress func(build.ProgressEvent)) (string, error) {
	if _, err := b.sequencedBuilder.Deploy(ctx, req, progress); err != nil {
		return "", err
	}
	return "", errors.New("container did not start")
}

func TestPreviewCleanup_FailedFirstDeployIsRemoved(t *testing.T) {
	rt, db, secret, builder := setUpPreviewApp(t)
	ctx := context.Background()
	rt.builder = savesThenFailsBuilder{builder}
	if rec := openPR(t, rt, secret, 1); rec.Code != http.StatusInternalServerError {
		t.Fatalf("open: status = %d, want 500", rec.Code)
	}
	svc, err := db.GetDesiredService(ctx, "web-pr-1")
	if err != nil {
		t.Fatal(err)
	}
	if !looksLikePreviewService(*svc) || svc.AppID != "web-pr-1" {
		t.Fatalf("service app = %q, environment = %q, want it linked and tagged", svc.AppID, svc.EnvironmentID)
	}
	if rec := rt.teardownAndRecord(t, "web", 1); rec.Code != http.StatusOK {
		t.Fatalf("teardown: status = %d, %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(ctx, "web-pr-1"); !errors.Is(err, store.ErrServiceNotFound) {
		t.Errorf("service error = %v, want it gone", err)
	}
}

func TestPreviewCleanup_ServiceWithoutAppRowIsReportedAsLeft(t *testing.T) {
	rt, db, _, _ := setUpPreviewApp(t)
	seedApp(t, db, "web-pr-1")
	seedPreviewRow(t, db, "p1", "web", 1, store.PreviewStatusFailed, time.Now())
	if rec := rt.teardownAndRecord(t, "web", 1); rec.Code != http.StatusMultiStatus || !strings.Contains(rec.Body.String(), "web-pr-1") {
		t.Fatalf("teardown: status = %d, %s, want 207 naming the service", rec.Code, rec.Body.String())
	}
	if got := previewPRs(t, rt)[1]; got != store.PreviewStatusRemoving {
		t.Errorf("preview status = %q, want removing", got)
	}
}

func TestPreviewCleanup_PushOverAnUnownedServiceIsRefused(t *testing.T) {
	rt, db, secret, _ := setUpPreviewApp(t)
	seedApp(t, db, "web-pr-1")
	seedPreviewRow(t, db, "p1", "web", 1, store.PreviewStatusFailed, time.Now())
	if rec := openPR(t, rt, secret, 1); rec.Code != http.StatusConflict {
		t.Errorf("push: status = %d, want 409", rec.Code)
	}
}

func TestPreviewCleanup_OlderStaticSiteWithoutAppRowIsReportedAsLeft(t *testing.T) {
	rt, db, _, _ := setUpPreviewApp(t)
	ctx := context.Background()
	if err := db.SaveStaticSite(ctx, store.StaticSite{Name: "web-pr-1", RootDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	seedPreviewRow(t, db, "p1", "web", 1, store.PreviewStatusActive, time.Now().Add(time.Hour))
	if rec := rt.teardownAndRecord(t, "web", 1); rec.Code != http.StatusMultiStatus || !strings.Contains(rec.Body.String(), "web-pr-1") {
		t.Errorf("teardown: status = %d, %s, want 207 naming the site", rec.Code, rec.Body.String())
	}
	if _, err := db.GetStaticSite(ctx, "web-pr-1"); err != nil {
		t.Errorf("the older site was removed: %v", err)
	}
}

// seedOlderApp gives the preview's name to an app from before every preview row.
func seedOlderApp(t *testing.T, db *store.DB, name, envID string) {
	t.Helper()
	ctx := context.Background()
	const at = "2026-01-01T00:00:00Z"
	if err := db.SaveProject(ctx, store.Project{ID: "preview-web", Name: "web previews", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: envID, ProjectID: "preview-web", Name: "Preview", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	seedPreviewTaggedService(t, db, name, envID)
	if err := db.SaveApp(ctx, store.App{ID: name, Name: name, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceApp(ctx, name, name); err != nil {
		t.Fatal(err)
	}
}

func TestPreviewCleanup_OlderAppIsKeptEvenWhenTagged(t *testing.T) {
	rt, db, secret, _ := setUpPreviewApp(t)
	ctx := context.Background()
	seedOlderApp(t, db, "web-pr-1", "preview-env-web")
	seedPreviewRow(t, db, "p1", "web", 1, store.PreviewStatusActive, time.Now())
	row, err := db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 1)
	if err != nil {
		t.Fatal(err)
	}

	if rec := openPR(t, rt, secret, 1); rec.Code != http.StatusConflict {
		t.Errorf("push over an older app: status = %d, want 409", rec.Code)
	}
	if held, _, msg := rt.holdForkPreview(ctx, store.GitSource{}, row, *row); held != nil {
		t.Errorf("fork hold = %+v (%s), want the row kept as removing", held, msg)
	}
	if rec := rt.teardownAndRecord(t, "web", 1); rec.Code != http.StatusMultiStatus {
		t.Errorf("teardown: status = %d, want 207", rec.Code)
	}
	if _, err := db.GetDesiredService(ctx, "web-pr-1"); err != nil {
		t.Errorf("the older app was removed: %v", err)
	}
}

func TestPreviewCleanup_OlderAppWithoutServicesIsKept(t *testing.T) {
	rt, db, _, _ := setUpPreviewApp(t)
	ctx := context.Background()
	if err := db.SaveApp(ctx, store.App{ID: "web-pr-1", Name: "web-pr-1", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveStaticSite(ctx, store.StaticSite{Name: "docs", Owner: "web-pr-1", RootDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	seedPreviewRow(t, db, "p1", "web", 1, store.PreviewStatusActive, time.Now())
	if rec := rt.teardownAndRecord(t, "web", 1); rec.Code != http.StatusOK {
		t.Fatalf("teardown: status = %d, %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetAppByName(ctx, "web-pr-1"); err != nil {
		t.Errorf("the older app was removed: %v", err)
	}
	if _, err := db.GetStaticSite(ctx, "docs"); err != nil {
		t.Errorf("its static site was removed: %v", err)
	}
}

func TestPreviewCleanup_ReopenedAtTheCapStaysRemoving(t *testing.T) {
	rt, db, secret, _ := setUpPreviewApp(t)
	openPR(t, rt, secret, 1)
	seedPreviewRow(t, db, "p2", "web", 2, store.PreviewStatusRemoving, time.Now())
	rt.previewLimits = PreviewLimits{MaxPerApp: 1}
	if err := db.SavePreviewAppSettings(context.Background(), store.PreviewAppSettings{AppName: "web", OnLimit: store.PreviewOnLimitReject}); err != nil {
		t.Fatal(err)
	}
	rec := sendPullRequestWebhook(rt, secret, githubPullRequestBody("reopened", 2, "sha2", "main"))
	if !strings.Contains(rec.Body.String(), "still being removed") {
		t.Errorf("reopen: status = %d, body = %q", rec.Code, rec.Body.String())
	}
	if got := previewPRs(t, rt)[2]; got != store.PreviewStatusRemoving {
		t.Errorf("preview status = %q, want removing", got)
	}
}

type deleteSpyStore struct {
	AppStore
	onDelete func()
}

func (s deleteSpyStore) DeleteDesiredService(ctx context.Context, name string) error {
	s.onDelete()
	return s.AppStore.DeleteDesiredService(ctx, name)
}

func TestPreviewCleanup_RemovingIsSavedBeforeTheFirstDelete(t *testing.T) {
	rt, _, secret, _ := setUpPreviewApp(t)
	openPR(t, rt, secret, 1)
	seen := ""
	rt.apps = deleteSpyStore{AppStore: rt.apps, onDelete: func() { seen = previewPRs(t, rt)[1] }}
	if rec := rt.teardownAndRecord(t, "web", 1); rec.Code != http.StatusOK {
		t.Fatalf("teardown: status = %d, %s", rec.Code, rec.Body.String())
	}
	if seen != store.PreviewStatusRemoving {
		t.Errorf("status at the first delete = %q, want removing", seen)
	}
}
