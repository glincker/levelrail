package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// webList pulls the quoted strings of one exported array out of pageBundle.ts.
func webList(t *testing.T, name string) []string {
	t.Helper()
	src, err := os.ReadFile("../../web/src/lib/pageBundle.ts")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)export const ` + name + `[^=]*= \[(.*?)\n\]`).FindSubmatch(src)
	if m == nil {
		t.Fatalf("%s not found", name)
	}
	var out []string
	for _, q := range regexp.MustCompile(`'([^']+)'`).FindAllSubmatch(m[1], -1) {
		out = append(out, string(q[1]))
	}
	return out
}

func TestPageBundleListsMatchWeb(t *testing.T) {
	for name, want := range map[string][]string{"APP_BUNDLE_TEMPLATES": appBundleTemplates, "HOME_BUNDLE_PATHS": homeBundlePaths, "LOGS_BUNDLE_TEMPLATES": logsBundleTemplates} {
		got := webList(t, name)
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("%s differs between web and server", name)
		}
	}
}

func TestPageBundleListsAreReadsOnly(t *testing.T) {
	for _, p := range append(append([]string{}, appBundleTemplates...), homeBundlePaths...) {
		if strings.Contains(p, "refresh=") || strings.Contains(p, "/stream") || strings.Contains(p, "from=") {
			t.Errorf("%s does not belong in a bundle", p)
		}
	}
}

// assertBundleMatches checks each entry against the caller's own GET of that path.
func assertBundleMatches(t *testing.T, h http.Handler, c shellCaller, bundle string, paths []string) map[string]shellLiveEntry {
	t.Helper()
	rec := c.get(h, bundle)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s = %d %s", bundle, rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}
	var got shellLiveResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		one := c.get(h, path)
		e, present := got.Entries[path]
		jsonBody := strings.HasPrefix(one.Header().Get("Content-Type"), "application/json")
		want := jsonBody && (one.Code == http.StatusOK || one.Code == http.StatusNotFound)
		if want != present {
			t.Errorf("entry %s present=%v but GET = %d %s", path, present, one.Code, one.Header().Get("Content-Type"))
			continue
		}
		if present && e.Status != one.Code {
			t.Errorf("entry %s status %d, GET = %d", path, e.Status, one.Code)
		}
	}
	for path := range got.Entries {
		found := false
		for _, p := range paths {
			found = found || p == path
		}
		if !found {
			t.Errorf("entry %s is not on the fixed list", path)
		}
	}
	return got.Entries
}

func appBundleFor(name string) []string {
	out := make([]string, len(appBundleTemplates))
	for i, p := range appBundleTemplates {
		out[i] = strings.ReplaceAll(p, "{name}", name)
	}
	return out
}

func TestPageBundle_LogsViewServesOnlyItsList(t *testing.T) {
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "bundle-app", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	paths := make([]string, len(logsBundleTemplates))
	for i, p := range logsBundleTemplates {
		paths[i] = strings.ReplaceAll(p, "{name}", "bundle-app")
	}
	assertBundleMatches(t, rt.Handler(), shellCaller{cookie: admin}, "/api/v1/apps/bundle-app/bundle?view=logs", paths)
}

func TestPageBundle_AdminMatchesEndpoints(t *testing.T) {
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "bundle-app", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	h := rt.Handler()
	c := shellCaller{cookie: admin}
	entries := assertBundleMatches(t, h, c, "/api/v1/apps/bundle-app/bundle", appBundleFor("bundle-app"))
	if e, ok := entries["/api/v1/apps/bundle-app"]; !ok || e.Status != http.StatusOK {
		t.Errorf("app entry = %+v present=%v", e, ok)
	}
	assertBundleMatches(t, h, c, "/api/v1/home/bundle", homeBundlePaths)
}

func TestPageBundle_TeamMemberNeverSeesOtherTenantApp(t *testing.T) {
	f := newTeamFixture(t)
	h := f.rt.Handler()
	for _, role := range allTeamRoles {
		t.Run(role, func(t *testing.T) {
			c := shellCaller{cookie: f.cookies[role]}
			own := assertBundleMatches(t, h, c, "/api/v1/apps/"+appA+"/bundle", appBundleFor(appA))
			if e, ok := own["/api/v1/apps/"+appA]; ok && e.Status != http.StatusOK {
				t.Errorf("own app entry status %d", e.Status)
			}
			rec := c.get(h, "/api/v1/apps/"+appB+"/bundle")
			if rec.Code == http.StatusOK {
				var got shellLiveResponse
				if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
				for path, e := range got.Entries {
					if e.Status == http.StatusOK && strings.Contains(path, appB) {
						t.Errorf("entry %s of another tenant's app answered 200: %s", path, e.Body)
					}
				}
			}
			home := assertBundleMatches(t, h, c, "/api/v1/home/bundle", homeBundlePaths)
			for path, e := range home {
				if strings.Contains(string(e.Body), teamB) || strings.Contains(string(e.Body), projB) {
					t.Errorf("home entry %s leaks team B: %s", path, e.Body)
				}
			}
		})
	}
}

func TestPageBundle_ReadOnlyTokenAndAnonymous(t *testing.T) {
	rt, db := newTestRouter(t)
	_ = loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "bundle-app", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	plain := "page-bundle-read-token-1"
	if err := db.SaveAPIToken(context.Background(), store.APIToken{ID: "tok_page_bundle_read", Name: "page-bundle", TokenHash: hashToken(plain), Abilities: []string{AbilityRead}}); err != nil {
		t.Fatal(err)
	}
	h := rt.Handler()
	assertBundleMatches(t, h, shellCaller{token: plain}, "/api/v1/apps/bundle-app/bundle", appBundleFor("bundle-app"))
	for _, p := range []string{"/api/v1/apps/bundle-app/bundle", "/api/v1/home/bundle"} {
		if rec := (shellCaller{}).get(h, p); rec.Code != http.StatusUnauthorized {
			t.Fatalf("anonymous %s = %d, want 401", p, rec.Code)
		}
	}
}

func TestPageBundle_OddAppNameReplaysNothing(t *testing.T) {
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	rec := (shellCaller{cookie: admin}).get(rt.Handler(), "/api/v1/apps/a%3Fb=1/bundle")
	if rec.Code == http.StatusOK {
		var got shellLiveResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Entries) != 0 {
			t.Fatalf("entries for an invalid name: %v", got.Entries)
		}
	}
}
