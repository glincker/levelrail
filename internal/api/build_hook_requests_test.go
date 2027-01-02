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

	"github.com/glincker/levelrail/internal/store"
)

func listHookRequests(t *testing.T, rt *Router, cookie *http.Cookie, hookID string) []buildHookRequestResource {
	t.Helper()
	rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/build-hooks/"+hookID+"/requests", ""))
	var out []buildHookRequestResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != http.StatusOK || err != nil {
		t.Fatalf("list = %d: %s", rec.Code, rec.Body.String())
	}
	return out
}

func waitHookRequest(t *testing.T, rt *Router, cookie *http.Cookie, hookID, id, prefix string) buildHookRequestResource {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		for _, q := range listHookRequests(t, rt, cookie, hookID) {
			if q.ID == id && strings.HasPrefix(q.Result, prefix) {
				return q
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("request %s never got a %q result", id, prefix)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestBuildHookRequestHistoryKeepsNoSecrets(t *testing.T) {
	rt, _, cookie := newSafetyRouter(t, stubResolver{})
	res := createHook(t, rt, cookie, `{"name":"cms","branch":"main","allowed_cidrs":["203.0.113.0/24"]}`)
	postHook(rt, res.Path, `{"title":"private-title"}`)
	postHookFrom(rt, res.Path, "", "198.51.100.1:1000")
	postHook(rt, buildHookURLPrefix+res.ID+"/wrong", "")

	reqs := listHookRequests(t, rt, cookie, res.ID)
	if len(reqs) != 2 {
		t.Fatalf("requests = %+v, want one accepted and one refused", reqs)
	}
	refused, accepted := reqs[0], reqs[1]
	if refused.Outcome != store.BuildHookRequestRefused || refused.Reason != "source address not allowed" {
		t.Errorf("refused = %+v", refused)
	}
	if accepted.Outcome != store.BuildHookRequestAccepted || accepted.Ref != "main" {
		t.Errorf("accepted = %+v", accepted)
	}
	waitHookRequest(t, rt, cookie, res.ID, accepted.ID, "failed:")
	body := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/build-hooks/"+res.ID+"/requests", "")).Body.String()
	for _, secret := range []string{res.Token, "private-title", "198.51.100.1"} {
		if strings.Contains(body, secret) {
			t.Errorf("history leaks %q: %s", secret, body)
		}
	}
}

func TestBuildHookRequestRunAgain(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, stubResolver{})
	res := createHook(t, rt, cookie, `{"name":"cms"}`)
	other := createHook(t, rt, cookie, `{"name":"other"}`)
	sha := strings.Repeat("a", 40)
	for _, q := range []store.BuildHookRequest{
		{ID: "bhr_ok", Outcome: store.BuildHookRequestAccepted, Ref: "main", SHA: sha},
		{ID: "bhr_no", Outcome: store.BuildHookRequestRefused, Reason: "rate limited"},
	} {
		q.HookID, q.ServiceName, q.ReceivedAt = res.ID, "web", time.Now()
		if err := db.RecordBuildHookRequest(context.Background(), q, 10); err != nil {
			t.Fatal(err)
		}
	}
	run := func(hookID, id string) *httptest.ResponseRecorder {
		return serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/build-hooks/"+hookID+"/requests/"+id+"/run", ""))
	}
	if got := run(res.ID, "bhr_no").Code; got != http.StatusConflict {
		t.Errorf("run refused = %d, want 409", got)
	}
	if got := run(other.ID, "bhr_ok").Code; got != http.StatusNotFound {
		t.Errorf("run under another hook = %d, want 404", got)
	}
	rec := run(res.ID, "bhr_ok")
	var again buildHookRequestResource
	if err := json.Unmarshal(rec.Body.Bytes(), &again); rec.Code != http.StatusAccepted || err != nil {
		t.Fatalf("run = %d: %s", rec.Code, rec.Body.String())
	}
	done := waitHookRequest(t, rt, cookie, res.ID, again.ID, "failed:")
	if done.ReplayOf != "bhr_ok" || done.Ref != "main" || done.SHA != sha {
		t.Errorf("replay = %+v, want the same ref and sha", done)
	}
	entries, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{Method: http.MethodPost, Search: "bhr_ok/run"})
	if err != nil || len(entries) == 0 {
		t.Errorf("audit entries = %d, %v; want the run recorded", len(entries), err)
	}
}

func TestBuildHookRequestRunAgainNeedsDeployAbility(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, stubResolver{})
	res := createHook(t, rt, cookie, `{"name":"cms"}`)
	token := seedMatrixToken(t, db, "reader", []string{AbilityRead})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/web/build-hooks/"+res.ID+"/requests/bhr_x/run", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	if got := serve(rt, req).Code; got != http.StatusForbidden {
		t.Fatalf("read token run = %d, want 403", got)
	}
}

// A commit pinned on the app's own branch can be one the branch has left, so the mount guard must judge the commit.
func TestBuildHookRequestRunAgainHostMountNeedsRoot(t *testing.T) {
	sha := strings.Repeat("a", 40)
	for name, tc := range map[string]struct {
		branch string
		old    store.BuildHookRequest
		want   int
	}{
		"own branch, pinned commit": {"", store.BuildHookRequest{Ref: "main", SHA: sha}, http.StatusForbidden},
		"commit only":               {"", store.BuildHookRequest{SHA: sha}, http.StatusForbidden},
		"other branch, no commit":   {"", store.BuildHookRequest{Ref: "feature"}, http.StatusForbidden},
		"hook branch only":          {"feature", store.BuildHookRequest{}, http.StatusForbidden},
		"own branch, no commit":     {"", store.BuildHookRequest{Ref: "main"}, http.StatusAccepted},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			token := bindMountApp(t, db, []string{AbilityRead, AbilityDeploy})
			seedGitSourceForSchedule(t, db)
			rt.resolveBranchSHA = func(context.Context, string, string, string) (string, error) {
				return "", errors.New("remote unreachable")
			}
			ctx := context.Background()
			if err := db.CreateBuildHook(ctx, store.BuildHook{ID: "bh_1", ServiceName: "web", Name: "ci", Branch: tc.branch, TokenHash: "h", CreatedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
			tc.old.ID, tc.old.HookID, tc.old.ServiceName, tc.old.Outcome, tc.old.ReceivedAt = "bhr_old", "bh_1", "web", store.BuildHookRequestAccepted, time.Now()
			if err := db.RecordBuildHookRequest(ctx, tc.old, 10); err != nil {
				t.Fatal(err)
			}
			rec := serve(rt, bearerRequest(http.MethodPost, "/api/v1/apps/web/build-hooks/bh_1/requests/bhr_old/run", "", token))
			if rec.Code != tc.want {
				t.Fatalf("run again = %d: %s, want %d", rec.Code, rec.Body.String(), tc.want)
			}
			reqs, err := db.ListBuildHookRequests(ctx, "bh_1")
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == http.StatusForbidden && len(reqs) != 1 {
				t.Errorf("a refused run left %d requests, want only the old one", len(reqs))
			}
		})
	}
}

// runStoredBuildHook runs one hook directly and returns the outcome saved on the hook and on its request.
func runStoredBuildHook(ctx context.Context, t *testing.T, rt *Router, db *store.DB) (hook, request string) {
	t.Helper()
	bg := context.Background()
	h := store.BuildHook{ID: "bh_1", ServiceName: "web", Name: "ci", Branch: "main", TokenHash: "h", CreatedAt: time.Now()}
	if err := db.CreateBuildHook(bg, h); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordBuildHookRequest(bg, store.BuildHookRequest{ID: "bhr_1", HookID: h.ID, ServiceName: "web", Outcome: store.BuildHookRequestAccepted, Result: "triggered", ReceivedAt: time.Now()}, 10); err != nil {
		t.Fatal(err)
	}
	rt.runBuildHook(ctx, h, buildHookPayload{}, "bhr_1", &gitCommit{})
	saved, err := db.GetBuildHook(bg, h.ID)
	if err != nil {
		t.Fatal(err)
	}
	req, err := db.GetBuildHookRequest(bg, h.ID, "bhr_1")
	if err != nil {
		t.Fatal(err)
	}
	return saved.LastResult, req.Result
}

// A run that hit its time limit must not stay "triggered" forever.
func TestBuildHookOutcomeSavedAfterDeadline(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, stubResolver{})
	seedGitSourceForSchedule(t, db)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rt.resolveBranchSHA = func(ctx context.Context, _, _, _ string) (string, error) {
		cancel()
		return "", ctx.Err()
	}
	hook, request := runStoredBuildHook(ctx, t, rt, db)
	if !strings.HasPrefix(hook, "failed: ") || !strings.HasPrefix(request, "failed: ") {
		t.Errorf("hook result = %q, request result = %q; want both failed", hook, request)
	}
}

func TestBuildHookOutcomeHidesGitCredentials(t *testing.T) {
	const repo, token = "https://bot:urlpass99@example.com/org/web.git", "deploytok77" //nolint:gosec // fake credentials the outcome must hide
	lookup := func(context.Context, string, string, string) (string, error) {
		return "", errors.New("list " + repo + " with " + token + ": connection refused")
	}
	for name, protected := range map[string]bool{"protected environment": true, "direct deploy": false} {
		for cause, tokenErr := range map[string]error{"connection refused": nil, "vault sealed": errors.New("read " + repo + ": vault sealed")} {
			t.Run(name+", "+cause, func(t *testing.T) {
				var rt *Router
				var db *store.DB
				if protected {
					rt, db, _, _ = newProtectedSafetyRouter(t, nil)
				} else {
					rt, db, _ = newSafetyRouter(t, stubResolver{})
				}
				ctx := context.Background()
				if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "web", RepoURL: repo, Branch: "main", BuildType: "dockerfile"}); err != nil {
					t.Fatal(err)
				}
				secrets := newFakeGitSourceSecrets()
				if err := secrets.SetValue(ctx, store.GitSourceSecretsKey("web"), gitSourceTokenKey, token); err != nil {
					t.Fatal(err)
				}
				secrets.resolveErr = tokenErr
				rt.gitSourceSecrets, rt.resolveBranchSHA = secrets, lookup
				hook, request := runStoredBuildHook(ctx, t, rt, db)
				for _, got := range []string{hook, request} {
					if strings.Contains(got, "urlpass99") || strings.Contains(got, token) || !strings.HasPrefix(got, "failed: ") || !strings.Contains(got, cause) {
						t.Errorf("saved result = %q, want the cause without credentials", got)
					}
				}
			})
		}
	}
}
