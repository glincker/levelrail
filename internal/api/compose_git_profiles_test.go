package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/sourcecache"
)

const profiledPushFile = "services:\n  web:\n    image: nginx:1.27\n  worker:\n    image: nginx:1.27\n    profiles: [jobs]\n"

func setComposeProfiles(t *testing.T, e *pushEnv, body string, want int) string {
	t.Helper()
	rec := httptest.NewRecorder()
	e.rt.Handler().ServeHTTP(rec, authedRequest(t, e.cookie, http.MethodPut, "/api/v1/apps/stack/compose-profiles", body))
	if rec.Code != want {
		t.Fatalf("set profiles %s = %d %s", body, rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

func stackSize(t *testing.T, e *pushEnv) int {
	t.Helper()
	members, err := e.db.ListServicesByApp(context.Background(), "stack")
	if err != nil {
		t.Fatal(err)
	}
	return len(members)
}

func TestComposeProfiles_GitPushStartsOnlyChosenProfiles(t *testing.T) {
	e := newPushEnv(t)
	seedPushStack(t, e)
	token := e.issue(t, "stack")
	repo, _ := pushWorkRepo(t, map[string]string{"compose.yaml": profiledPushFile})
	if err := pushTo(repo, e.remoteURL("stack"), token, pushMain); err != nil {
		t.Fatalf("push: %v", err)
	}
	if n := stackSize(t, e); n != 1 {
		t.Fatalf("members with no profile chosen = %d", n)
	}
	setComposeProfiles(t, e, `{"profiles":["bad name"]}`, http.StatusBadRequest)
	setComposeProfiles(t, e, `{}`, http.StatusBadRequest)
	body := setComposeProfiles(t, e, `{"profiles":["jobs","jobs"]}`, http.StatusOK)
	if !strings.Contains(body, `"selected":["jobs"]`) || !strings.Contains(body, `"available":["jobs"]`) {
		t.Fatalf("profiles = %s", body)
	}
	pushCommit(t, repo, worktreeDir(t, repo), map[string]string{"README.md": "again"}, "again")
	if err := pushTo(repo, e.remoteURL("stack"), token, pushMain); err != nil {
		t.Fatalf("push: %v", err)
	}
	if n := stackSize(t, e); n != 2 {
		t.Fatalf("members with jobs chosen = %d", n)
	}
}

func TestComposeProfiles_HeldPushKeepsItsProfiles(t *testing.T) {
	for _, tc := range []struct {
		name, atPush, atApproval string
		want                     int
	}{
		{"chosen at push", `{"profiles":["jobs"]}`, `{"profiles":[]}`, 2},
		{"none at push", `{"profiles":[]}`, `{"profiles":["jobs"]}`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			enableAllExperimental()
			db := openTestDB(t)
			b := &pushTestBuilder{fakeBuilder: newFakeBuilder("web:x", nil)}
			rt := NewRouter(nil, testBrand(), db, WithBuilder(b), WithSourceCache(sourcecache.New(sourcecache.Config{Dir: t.TempDir()}, nil)), WithDeploySafety(db, nil))
			e := newPushEnvFor(t, rt, db, loginTestSession(t, rt, db), b)
			seedPushStack(t, e)
			token := e.issue(t, "stack")
			protectStackWeb(t, db)
			setComposeProfiles(t, e, tc.atPush, http.StatusOK)
			repo, _ := pushWorkRepo(t, map[string]string{"compose.yaml": profiledPushFile})
			if err := pushTo(repo, e.remoteURL("stack"), token, pushMain); err != nil {
				t.Fatalf("a held push is not a failure: %v", err)
			}
			setComposeProfiles(t, e, tc.atApproval, http.StatusOK)
			approveStackHold(t, rt, db)
			if n := stackSize(t, e); n != tc.want {
				t.Fatalf("members after approval = %d, want %d", n, tc.want)
			}
		})
	}
}
