package api

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

type docRoute struct{ method, path string }

// Routes registered from a built-up string, which the source scan cannot read.
// Each marker must still be in its file, so a removed registration fails here.
var dynamicDocRoutes = []struct {
	file, marker, method, prefix string
	paths                        []string
}{
	{"resource_labels.go", `"GET "+base`, "GET", "/api/v1/", []string{"apps/{name}/labels", "databases/{name}/labels", "stacks/{name}/labels"}},
	{"resource_labels.go", `"PUT "+base`, "PUT", "/api/v1/", []string{"apps/{name}/labels", "databases/{name}/labels", "stacks/{name}/labels"}},
	{"resource_labels.go", `"PATCH "+base`, "PATCH", "/api/v1/", []string{"apps/{name}/labels", "databases/{name}/labels", "stacks/{name}/labels"}},
	{"cloud_inventory.go", `base+"azure/resource-groups"`, "GET", "/api/v1/cloud-accounts/{id}/azure/", []string{"resource-groups"}},
	{"cloud_inventory.go", `base+"azure/virtual-machines"`, "GET", "/api/v1/cloud-accounts/{id}/azure/", []string{"virtual-machines"}},
	{"cloud_inventory.go", `base+"azure/disks"`, "GET", "/api/v1/cloud-accounts/{id}/azure/", []string{"disks"}},
	{"cloud_inventory.go", `base+"azure/databases"`, "GET", "/api/v1/cloud-accounts/{id}/azure/", []string{"databases"}},
	{"cloud_inventory.go", `base+"gcp/instances"`, "GET", "/api/v1/cloud-accounts/{id}/gcp/", []string{"instances"}},
	{"cloud_inventory.go", `base+"gcp/disks"`, "GET", "/api/v1/cloud-accounts/{id}/gcp/", []string{"disks"}},
	{"cloud_inventory.go", `base+"gcp/sql-instances"`, "GET", "/api/v1/cloud-accounts/{id}/gcp/", []string{"sql-instances"}},
	{"loki.go", `"GET "+base+"/query_range"`, "GET", "/api/v1/loki/", []string{"query_range"}},
	{"loki.go", `"POST "+base+"/query_range"`, "POST", "/api/v1/loki/", []string{"query_range"}},
	{"loki.go", `"GET "+base+"/query"`, "GET", "/api/v1/loki/", []string{"query"}},
	{"loki.go", `"POST "+base+"/query"`, "POST", "/api/v1/loki/", []string{"query"}},
}

// Mentions that are not Levelrail routes, as "page METHOD path" with the reason.
var docRouteAllow = map[string]string{
	"functions.md POST /api/links":              "route of the example url-shortener app",
	"migration-reference.md POST /api/v2/login": "CapRover's login route",
}

var (
	docRouteRegistration = regexp.MustCompile(`\bHandle(?:Func)?\(\s*"(?:([A-Z]+) )?(/[^"]*)"`)
	docRouteMention      = regexp.MustCompile("\\b(GET|HEAD|POST|PUT|PATCH|DELETE)(?:`?\\s*\\|\\s*`?|\\s+`?)(?:https?://[^/\\s`|]+)?" +
		"(/(?:api|scim)/(?:\\{[^}`\\s]*\\}|\\[[^\\]`\\s]*\\]|[^\\s`|)\"',{}\\[\\]])*)")
	docRouteQuery    = regexp.MustCompile(`\[\?[^\]]*\]`)
	docRouteOptional = regexp.MustCompile(`\[([^\]]*)\]`)
	docRouteChoice   = regexp.MustCompile(`\{([^}]*[,|][^}]*)\}`)
)

func registeredDocRoutes(t *testing.T) []docRoute {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var routes []docRoute
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f) //nolint:gosec // globbed sources in the package dir
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range docRouteRegistration.FindAllStringSubmatch(string(src), -1) {
			routes = append(routes, docRoute{m[1], m[2]})
		}
	}
	if len(routes) == 0 {
		t.Fatal("parsed zero routes")
	}
	for _, d := range dynamicDocRoutes {
		src, err := os.ReadFile(d.file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(src), d.marker) {
			t.Fatalf("%s no longer registers %s: update dynamicDocRoutes", d.file, d.marker)
		}
		for _, p := range d.paths {
			routes = append(routes, docRoute{d.method, d.prefix + p})
		}
	}
	return routes
}

// docPathRegistered matches a concrete path: a route wildcard takes any
// segment, a doc placeholder only matches a route wildcard.
func docPathRegistered(routes []docRoute, method, path string) bool {
	got := strings.Split(strings.TrimRight(path, "/"), "/")
	for _, r := range routes {
		if r.method != "" && r.method != method && (method != "HEAD" || r.method != "GET") {
			continue
		}
		want := strings.Split(strings.TrimRight(r.path, "/"), "/")
		have := got
		if strings.HasSuffix(want[len(want)-1], "...}") {
			want = want[:len(want)-1]
			if len(have) < len(want) {
				continue
			}
			have = have[:len(want)]
		}
		if len(want) != len(have) {
			continue
		}
		ok := true
		for i := range want {
			if !strings.HasPrefix(want[i], "{") && want[i] != have[i] {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// docMentionRegistered expands doc shorthand: [?query] is dropped, one of the
// [optional] forms must exist, and every {a,b} or {a|b} choice must exist.
func docMentionRegistered(routes []docRoute, method, path string) bool {
	path = docRouteQuery.ReplaceAllString(path, "")
	path, _, _ = strings.Cut(path, "?")
	path = strings.TrimRight(path, ".:;*")
	if m := docRouteOptional.FindStringSubmatchIndex(path); m != nil {
		head, inner, tail := path[:m[0]], path[m[2]:m[3]], path[m[1]:]
		return docMentionRegistered(routes, method, head+tail) || docMentionRegistered(routes, method, head+inner+tail)
	}
	if m := docRouteChoice.FindStringSubmatchIndex(path); m != nil {
		for _, c := range strings.FieldsFunc(path[m[2]:m[3]], func(r rune) bool { return r == ',' || r == '|' }) {
			if !docMentionRegistered(routes, method, path[:m[0]]+c+path[m[1]:]) {
				return false
			}
		}
		return true
	}
	return docPathRegistered(routes, method, path)
}

func TestDocsNameOnlyRealRoutes(t *testing.T) {
	routes := registeredDocRoutes(t)
	root := filepath.Join("..", "..", "docs")
	used := map[string]bool{}
	mentions := 0
	var bad []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != root && (d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if ext := filepath.Ext(p); ext != ".md" {
			return nil
		}
		src, err := os.ReadFile(p) //nolint:gosec // walked docs folder
		if err != nil {
			return err
		}
		page, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		for _, m := range docRouteMention.FindAllStringSubmatch(string(src), -1) {
			mentions++
			if docMentionRegistered(routes, m[1], m[2]) {
				continue
			}
			key := filepath.ToSlash(page) + " " + m[1] + " " + strings.TrimRight(m[2], ".:;")
			if docRouteAllow[key] != "" {
				used[key] = true
				continue
			}
			bad = append(bad, key)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if mentions == 0 {
		t.Fatal("found no route mentions in docs")
	}
	if len(bad) > 0 {
		t.Errorf("docs name %d route(s) that are not registered:\n%s", len(bad), strings.Join(bad, "\n"))
	}
	for key := range docRouteAllow {
		if !used[key] {
			t.Errorf("stale docRouteAllow entry: %s", key)
		}
	}
}

func TestDocRouteGuardRejectsUnknownRoutes(t *testing.T) {
	routes := []docRoute{{"GET", "/api/v1/apps/{name}"}, {"DELETE", "/api/v1/apps/{name}/links/{id}"}}
	for _, c := range []struct {
		method, path string
		want         bool
	}{
		{"GET", "/api/v1/apps/web", true},
		{"DELETE", "/api/v1/apps/{name}/links[/{id}]", true},
		{"DELETE", "/api/v1/apps/{name}/links", false},
		{"POST", "/api/v1/apps/{name}", false},
		{"GET", "/api/v1/{apps,databases}/{name}", false},
		{"GET", "/api/v1/nope", false},
	} {
		if got := docMentionRegistered(routes, c.method, c.path); got != c.want {
			t.Errorf("%s %s: registered = %v, want %v", c.method, c.path, got, c.want)
		}
	}
}
