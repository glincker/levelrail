package api

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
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

// projectRegistrationRe captures the pattern of any mux.Handle or HandleFunc
// registration whose pattern contains /projects/{id}, with or without a method.
var projectRegistrationRe = regexp.MustCompile(`\.(?:HandleFunc|Handle)\(\s*"([^"]*/projects/\{id\}[^"]*)"`)

// projectAccessExempt lists registrations allowed to skip requireProjectAccess.
var projectAccessExempt = map[string]string{
	"GET /api/v1/projects/{id}/environments": "handler applies the grant rule itself",
}

// uncheckedProjectRoutes returns file:line and pattern for every project
// registration in src that does not wrap its handler with requireProjectAccess,
// plus how many project registrations it saw.
func uncheckedProjectRoutes(file, src string) (bad []string, matched int) {
	for i, line := range strings.Split(src, "\n") {
		m := projectRegistrationRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		matched++
		if strings.Contains(line, "requireProjectAccess(") {
			continue
		}
		if _, ok := projectAccessExempt[m[1]]; ok {
			continue
		}
		bad = append(bad, fmt.Sprintf("%s:%d %s", file, i+1, m[1]))
	}
	return bad, matched
}

// A write route added under /projects/{id} without requireProjectAccess would
// pass the probing tests above, so every registration is checked statically.
func TestProjectRouteRegistrationsCheckAccess(t *testing.T) {
	t.Run("checker flags a missing wrapper", func(t *testing.T) {
		cases := []struct {
			name, line string
			wantBad    int
		}{
			{"wrapped write", `mux.HandleFunc("POST /api/v1/projects/{id}/x", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.h)))`, 0},
			{"unwrapped write", `mux.HandleFunc("POST /api/v1/projects/{id}/x", rt.requireAbility(AbilityWrite, rt.h))`, 1},
			{"unwrapped Handle", `mux.Handle("DELETE /api/v1/projects/{id}", http.HandlerFunc(rt.h))`, 1},
			{"exempt read", `mux.HandleFunc("GET /api/v1/projects/{id}/environments", rt.requireAbility(AbilityRead, rt.h))`, 0},
			{"same path other method not exempt", `mux.HandleFunc("POST /api/v1/projects/{id}/environments", rt.requireAbility(AbilityWrite, rt.h))`, 1},
		}
		for _, c := range cases {
			bad, n := uncheckedProjectRoutes("fake.go", c.line)
			if n != 1 || len(bad) != c.wantBad {
				t.Errorf("%s: matched %d, offenders %v, want 1 match and %d offenders", c.name, n, bad, c.wantBad)
			}
		}
	})

	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no go files found: %v", err)
	}
	var bad []string
	total := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f) //nolint:gosec // globbed files in the package dir
		if err != nil {
			t.Fatal(err)
		}
		b, n := uncheckedProjectRoutes(f, string(src))
		bad, total = append(bad, b...), total+n
	}
	if total < 40 {
		t.Fatalf("only %d project route registrations found, the registration scan drifted", total)
	}
	if len(bad) > 0 {
		t.Errorf("project routes registered without requireProjectAccess:\n%s", strings.Join(bad, "\n"))
	}
}

// Project routes are registered only in routes*.go, the files projectIDRoutes
// scans, so a /projects/{id} route added anywhere else cannot skip the probes.
func TestProjectRoutes_RegisteredOnlyInScannedFiles(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`HandleFunc\("[A-Z]+ (/api/v1/projects/\{id\}[^"]*)"`)
	var stray []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || strings.HasPrefix(f, "routes") {
			continue
		}
		src, err := os.ReadFile(f) //nolint:gosec // package dir files
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			stray = append(stray, f+": "+m[1])
		}
	}
	if len(stray) > 0 {
		t.Errorf("project routes registered outside routes*.go (move them so the access probes cover them):\n%s", strings.Join(stray, "\n"))
	}
}

// An unknown project id answers 404 on the reads that once returned an empty 200.
func TestProjectRoutes_UnknownProjectIsNotFound(t *testing.T) {
	f := newTeamFixture(t)
	for _, path := range []string{"/api/v1/projects/p_missing/topology", "/api/v1/projects/p_missing/environments"} {
		if code, body := teamDo(t, f.rt, http.MethodGet, path, "", withCookie(f.cookies[store.TeamRoleOwner])); code != http.StatusNotFound {
			t.Errorf("GET %s = %d %s, want 404", path, code, body)
		}
	}
}
