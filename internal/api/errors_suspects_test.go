package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/erroringest"
	"github.com/glincker/levelrail/internal/repolayout"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

const (
	suspectShaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	suspectShaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	suspectShaC = "cccccccccccccccccccccccccccccccccccccccc"
	suspectShaD = "dddddddddddddddddddddddddddddddddddddddd"
)

func hasNote(s errorSuspectsResource, code string) bool {
	for _, n := range s.Notes {
		if n.Code == code {
			return n.Message != ""
		}
	}
	return false
}

func TestErrorSuspects(t *testing.T) {
	rt, db, _ := newErrorRouter(t)
	ctx := context.Background()
	seedWebAppForTest(t, db)
	now := time.Now().UTC().Truncate(time.Second)
	for _, a := range []struct {
		id, sha string
		ago     time.Duration
	}{{"dep-1", suspectShaA, 6 * time.Hour}, {"dep-2", suspectShaC, 3 * time.Hour}, {"dep-3", suspectShaD, time.Hour}} {
		done := now.Add(-a.ago)
		if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: a.id, ServiceName: "web", Image: "web:" + a.sha, CommitSHA: a.sha,
			Source: store.DeployAttemptSourceManual, Status: store.DeployAttemptStatusSucceeded, StartedAt: done, FinishedAt: &done}); err != nil {
			t.Fatal(err)
		}
	}
	secretmask.Add("hunter2-suspect-value")
	raw := `{"request":{"url":"https://x.test/?card=4111"},"exception":{"values":[{"type":"TypeError","value":"x","stacktrace":{"frames":[{"filename":"src/cart/total.ts","function":"sum","lineno":3}]}}]}}`
	issue := telemetry.ErrorIssue{Fingerprint: "fp", Title: "ping @team hunter2-suspect-value", Count: 2, FirstSeenNs: now.Add(-2 * time.Hour).UnixNano()}
	sample := func(release string) []telemetry.ErrorSample {
		return []telemetry.ErrorSample{{TimestampNs: issue.FirstSeenNs, Release: release, Raw: raw}}
	}
	git := suspectLookup{
		commits: func(_ context.Context, _, from, to string) ([]repolayout.Commit, string) {
			if from != suspectShaA || to != suspectShaC {
				return nil, "out_of_range"
			}
			return []repolayout.Commit{
				{SHA: suspectShaC, Message: "docs: \x1b[31mreadme", URL: "javascript:alert(1)"},
				{SHA: suspectShaB, Message: "fix: total hunter2-suspect-value", URL: "https://git.test/c/b"},
			}, ""
		},
		files: func(context.Context, string) (func(context.Context, string, string) ([]string, error), error) {
			return func(_ context.Context, base, head string) ([]string, error) {
				switch base + head {
				case suspectShaA + suspectShaB, suspectShaA + suspectShaC:
					return []string{"web/src/cart/total.ts"}, nil
				case suspectShaB + suspectShaC:
					return []string{"README.md"}, nil
				}
				return nil, errors.New("unexpected range")
			}, nil
		},
	}

	got, err := rt.errorSuspects(ctx, "web", issue, sample(""), git)
	if err != nil {
		t.Fatal(err)
	}
	if got.Deploy == nil || got.Deploy.DeployID != "dep-2" || got.MatchedBy != suspectMatchTime || got.Previous.DeployID != "dep-1" || got.Deploy.Live {
		t.Fatalf("deploy = %+v by %q previous %+v", got.Deploy, got.MatchedBy, got.Previous)
	}
	if len(got.Commits) != 2 || got.Commits[0].SHA != suspectShaB || !got.Commits[0].Likely || got.Commits[1].Likely {
		t.Fatalf("commits = %+v, want the one touching the stack first", got.Commits)
	}
	if got.Commits[1].URL != "" || strings.Contains(got.Commits[1].Summary, "\x1b") {
		t.Errorf("unsafe commit text kept: %+v", got.Commits[1])
	}
	if strings.Contains(got.Commits[0].Summary+got.Markdown, "hunter2") || strings.Contains(got.Markdown, "4111") {
		t.Errorf("secret or request data leaked: %s", got.Markdown)
	}
	if !strings.Contains(got.Markdown, "`ping @team") {
		t.Errorf("title is not a code span: %s", got.Markdown)
	}

	// An old tab reports the older build, whatever is live now.
	if got, _ = rt.errorSuspects(ctx, "web", issue, sample("web@"+suspectShaA[:8]), git); got.Deploy.DeployID != "dep-1" || got.MatchedBy != suspectMatchRelease || !hasNote(got, "no_previous") {
		t.Errorf("release match = %+v %+v", got.Deploy, got.Notes)
	}
	early := issue
	early.FirstSeenNs = now.Add(-9 * time.Hour).UnixNano()
	if got, _ = rt.errorSuspects(ctx, "web", early, nil, git); got.Deploy != nil || !hasNote(got, "no_deploy") {
		t.Errorf("before any deploy = %+v %+v", got.Deploy, got.Notes)
	}
	// Without a git source the deploy still shows.
	fromGit := suspectLookup{commits: rt.suspectCommits, files: rt.suspectFiles}
	if got, _ = rt.errorSuspects(ctx, "web", issue, sample(""), fromGit); got.Deploy == nil || !hasNote(got, "no_source") {
		t.Errorf("no source = %+v %+v", got.Deploy, got.Notes)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/apps/web/errors/nope/suspects", ""))
	if rec.Code != http.StatusNotFound {
		t.Errorf("unknown issue = %d %s", rec.Code, rec.Body)
	}
}

func TestErrorSuspectsReuseProviderAnswers(t *testing.T) {
	rt, db, tel := newErrorRouter(t)
	ctx := context.Background()
	seedWebAppForTest(t, db)
	if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "web", RepoURL: "https://git.test/o/web.git", Branch: "main"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for sha, ago := range map[string]time.Duration{suspectShaA: 3 * time.Hour, suspectShaC: 2 * time.Hour} {
		done := now.Add(-ago)
		if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "dep-" + sha[:1], ServiceName: "web", Image: "web:" + sha, CommitSHA: sha,
			Source: store.DeployAttemptSourceManual, Status: store.DeployAttemptStatusSucceeded, StartedAt: done, FinishedAt: &done}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tel.WriteErrorEvent(ctx, telemetry.ErrorEvent{ResourceID: "service:web", Fingerprint: "fp", Title: "boom", TimestampNs: now.UnixNano(), Raw: "{}"}, 5); err != nil {
		t.Fatal(err)
	}
	var opened atomic.Int32
	rt.repoLayoutSource = func(context.Context, string, string, string, repolayout.Hosts) (repolayout.Source, error) {
		opened.Add(1)
		return nil, errors.New("rate limited")
	}
	cookie := loginTestSession(t, rt, db)
	for range 3 {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/errors/fp/suspects", ""))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "history_unavailable") {
			t.Fatalf("suspects = %d %s", rec.Code, rec.Body)
		}
	}
	if n := opened.Load(); n != 1 {
		t.Errorf("provider asked %d times for one range, want 1", n)
	}

	// Concurrent readers share one comparison; another credential scope or range does not.
	var compared atomic.Int32
	release := make(chan struct{})
	git := rt.cachedSuspectLookup(suspectLookup{
		files: func(context.Context, string) (func(context.Context, string, string) ([]string, error), error) {
			return func(context.Context, string, string) ([]string, error) {
				compared.Add(1)
				<-release
				return []string{"a.go"}, nil
			}, nil
		},
	})
	compare := func(ctx context.Context, base string) {
		changed, err := git.files(ctx, "web")
		if err != nil {
			t.Error(err)
			return
		}
		if files, err := changed(ctx, base, suspectShaC); err != nil || len(files) != 1 {
			t.Errorf("files = %v %v", files, err)
		}
	}
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() { compare(ctx, suspectShaA) })
	}
	close(release)
	wg.Wait()
	if n := compared.Load(); n != 1 {
		t.Errorf("concurrent readers compared %d times, want 1", n)
	}
	compare(context.WithValue(ctx, teamScopeKey{}, &teamScope{}), suspectShaA)
	if n := compared.Load(); n != 2 {
		t.Errorf("team scoped caller reused another credential's answer (%d calls)", n)
	}
	compare(ctx, suspectShaB)
	if n := compared.Load(); n != 3 {
		t.Errorf("another range reused the answer (%d calls)", n)
	}
}

func TestSafeGitTextMasksSplitSecrets(t *testing.T) {
	secretmask.Add("split-suspect-value")
	for _, in := range []string{"split-\u200bsuspect-value", "split-sus\x1bpect-value", strings.Repeat("a", suspectTextMax-6) + "split-suspect-value"} {
		if got := safeGitText("x " + in); strings.Contains(got, "split-") || strings.Contains(got, "suspect-value") {
			t.Errorf("safeGitText(%q) = %q", in, got)
		}
	}
}

func TestFrameFileDropsUserData(t *testing.T) {
	for in, want := range map[string]string{ //nolint:gosec // fake credentials, the test asserts they are dropped
		"https://x.test/app.js#token=4111":          "https://x.test/app.js",
		"https://x.test/app.js?a=1#b":               "https://x.test/app.js",
		"https://bob:pw@x.test:8443/app.js":         "https://x.test:8443/app.js",
		"https:/\u200b/bob:pw@x.test/app.js":        "https://x.test/app.js",
		"https://x.test/node_modules/@scope/pkg.js": "https://x.test/node_modules/@scope/pkg.js",
		"src/@scope/total.ts":                       "src/@scope/total.ts",
	} {
		if got := displayFrameURL(in); got != want {
			t.Errorf("displayFrameURL(%q) = %q, want %q", in, got, want)
		}
	}
	ex := []erroringest.Exception{{Type: "E", Frames: []erroringest.Frame{{Filename: "https://bob:pw@x.test/app.js#token=4111"}}}} //nolint:gosec // fake credential, the test asserts it is dropped
	if md := suspectsMarkdown("web", telemetry.ErrorIssue{}, ex, errorSuspectsResource{}); strings.Contains(md, "bob") || strings.Contains(md, "4111") {
		t.Errorf("markdown keeps user data: %s", md)
	}
}
