package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// projectIDRoutes lists every registered route addressed by a project id, so a
// new /projects/{id} route is covered here without editing this file.
func projectIDRoutes(t *testing.T) []matrixRoute {
	t.Helper()
	var out, last []matrixRoute
	for _, r := range loadMatrixRoutes(t) {
		if r.pattern != "/api/v1/projects/{id}" && !strings.HasPrefix(r.pattern, "/api/v1/projects/{id}/") {
			continue
		}
		// Deleting the project last keeps every earlier probe meaningful if a check is missing.
		if r.key() == "DELETE /api/v1/projects/{id}" {
			last = append(last, r)
			continue
		}
		out = append(out, r)
	}
	if len(out) < 40 {
		t.Fatalf("only %d project routes found, the route scan drifted", len(out))
	}
	return append(out, last...)
}

func projectRoutePath(pattern, projectID string) string {
	return concretePathFor(pattern, "{id}", projectID)
}

// A caller with an IAM Deny on a project, or of another team, gets 404 (or 403
// from an ability check that runs first) on every project route.
func TestProjectRoutes_DeniedProjectAnswersNotFound(t *testing.T) {
	f := newTeamFixture(t)
	denied := storeUserWithAbilitiesForTest(t, f.db, "denied-all@example.com",
		[]string{AbilityRead, AbilityReadSensitive, AbilityWrite, AbilityWriteSensitive, AbilityDeploy})
	attachTestPolicy(t, f.db, "deny-proj-a", "Deny", "*", "project:"+projA, store.PrincipalTypeUser, denied.ID)
	callers := []struct {
		name, project string
		cookie        *http.Cookie
	}{
		{"iam deny", projA, sessionCookieForTest(t, f.rt, denied.ID)},
		{"other team developer", projB, f.cookies[store.TeamRoleDeveloper]},
		{"other team owner", projB, f.cookies[store.TeamRoleOwner]},
	}
	routes := projectIDRoutes(t)
	for _, c := range callers {
		var bad []string
		for _, r := range routes {
			path := projectRoutePath(r.pattern, c.project)
			if code, body := teamDo(t, f.rt, r.method, path, "", withCookie(c.cookie)); code != http.StatusNotFound && code != http.StatusForbidden {
				bad = append(bad, r.key()+" -> "+http.StatusText(code)+" "+strings.TrimSpace(body))
			}
		}
		if len(bad) > 0 {
			t.Errorf("%s reached a hidden project through:\n%s", c.name, strings.Join(bad, "\n"))
		}
		if _, err := f.db.GetProject(context.Background(), c.project); err != nil {
			t.Fatalf("%s: project %s after probes: %v", c.name, c.project, err)
		}
	}

	// The owning team still reaches every read route of its own project.
	for _, r := range routes {
		if r.method != http.MethodGet {
			continue
		}
		code, body := teamDo(t, f.rt, r.method, projectRoutePath(r.pattern, projA), "", withCookie(f.cookies[store.TeamRoleOwner]))
		if code == http.StatusNotFound && strings.Contains(body, "project not found") {
			t.Errorf("owner %s = %d %s, want access to its own project", r.key(), code, body)
		}
	}
}

// A granted guest reads the project its environment grant reveals and gets
// 404 on every route of a project it holds no grant in.
func TestProjectRoutes_GuestFollowsGrants(t *testing.T) {
	rt, db, cookie, guestID := guestProjectFixture(t)
	if err := db.SetUserEnvironmentGrants(context.Background(), guestID, []string{"env_open"}); err != nil {
		t.Fatal(err)
	}
	for _, r := range projectIDRoutes(t) {
		if r.method != http.MethodGet {
			continue
		}
		if code, body := teamDo(t, rt, r.method, projectRoutePath(r.pattern, "p_closed"), "", withCookie(cookie)); code != http.StatusNotFound && code != http.StatusForbidden {
			t.Errorf("guest %s on ungranted project = %d %s, want 404 or 403", r.key(), code, body)
		}
		if code, body := teamDo(t, rt, r.method, projectRoutePath(r.pattern, "p_open"), "", withCookie(cookie)); code == http.StatusNotFound && strings.Contains(body, "project not found") {
			t.Errorf("guest %s on granted project = %d %s, want access", r.key(), code, body)
		}
	}
}
