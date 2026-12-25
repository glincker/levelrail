package iac

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const gitAppDoc = `version: 1
kind: App
metadata: {name: web}
spec:
  source:
    repository: https://git.example.com/acme/shop
    branch: main
  service:
    build: {type: dockerfile, baseDirectory: apps/web, path: Dockerfile}
    port: 3000
`

// gitFake adds the git source endpoints; sources is keyed by app.
func gitFake(f *fakeCP) (sources map[string]map[string]any) {
	sources = map[string]map[string]any{}
	set := func(app string, b map[string]any) {
		s := sources[app]
		if s == nil {
			s = map[string]any{"branch": "main", "trigger_mode": "push", "report_status": true}
			sources[app] = s
		}
		for k, v := range b {
			s[k] = v
		}
		if id, _ := s["connection_id"].(string); id != "" {
			s["connection"] = map[string]any{"label": "acme-git"}
		}
	}
	f.route("GET", `/api/v1/apps/([^/]+)/git-source`, func(m []string, _ map[string]any) (any, error) {
		if s := sources[m[1]]; s != nil {
			return s, nil
		}
		return nil, errNotFound
	})
	for _, p := range []string{`git-source\?keep_unset=true`, `git-source/deploy-settings`} {
		f.route("PUT", `/api/v1/apps/([^/]+)/`+p, func(m []string, b map[string]any) (any, error) { set(m[1], b); return nil, nil })
	}
	f.route("PUT", `/api/v1/apps/([^/]+)/preview-settings`, func(m []string, b map[string]any) (any, error) {
		set(m[1], map[string]any{"preview_enabled": b["enabled"]})
		return nil, nil
	})
	f.route("POST", `/api/v1/apps/([^/]+)/git-source/(deploy|webhook/register)`, func(_ []string, _ map[string]any) (any, error) { return nil, nil })
	f.route("GET", `/api/v1/git-connections`, func(_ []string, _ map[string]any) (any, error) {
		return []any{map[string]any{"id": "gc1", "label": "acme-git", "instance_url": "https://git.example.com", "authorized": true}}, nil
	})
	return sources
}

func onlyChange(t *testing.T, p Plan) Change {
	t.Helper()
	if len(p.Changes) != 1 {
		t.Fatalf("changes = %+v", p.Changes)
	}
	return p.Changes[0]
}

const buildWrite = "POST /api/v1/apps/web/git-source/deploy"

func TestSourceCreateConnectsThenBuildsAndRoundTrips(t *testing.T) {
	f := newFake()
	sources := gitFake(f)
	doc := strings.NewReplacer("    branch: main\n", "    branch: main\n    connection: acme-git\n    previews: true\n    waitForCI: true\n    requiredChecks: [test]\n    tags: [\"v*\"]\n",
		"path: Dockerfile}", "path: Dockerfile, watchPaths: [\"apps/web/**\"]}").Replace(gitAppDoc)
	if out := applyAll(t, f, doc, Options{}); !out.OK() {
		t.Fatalf("apply = %+v", out.Results)
	}
	if f.apps["web"]["image"] != "web:pending" {
		t.Fatalf("image = %v", f.apps["web"]["image"])
	}
	if s := sources["web"]; s["build_path"] != "apps/web/Dockerfile" || s["connection_id"] != "gc1" || s["preview_enabled"] != true || s["tag_pattern"] != "v*" {
		t.Fatalf("source = %v", s)
	}
	if got := f.writes[len(f.writes)-1]; got != buildWrite {
		t.Fatalf("last write = %s, the build must start after everything is saved", got)
	}
	// The finished build replaces the image, which is never drift.
	f.apps["web"]["image"] = "web:abc123"
	if p := planFor(t, f, doc, Options{}); p.Pending() || p.Summary.Error > 0 {
		t.Fatalf("replan = %+v", p.Changes)
	}
	exp, err := Export(context.Background(), f, ExportOptions{})
	if err != nil || !strings.Contains(exp.Join(), "connection: acme-git") || strings.Contains(exp.Join(), "web:abc123") {
		t.Fatalf("export: %v\n%s", err, exp.Join())
	}
	if p := planFor(t, f, exp.Join(), Options{}); p.Pending() || p.Summary.Error > 0 {
		t.Fatalf("plan of the export = %+v", p.Changes)
	}
}

func TestSourceUpdateBuildsOnlyForBuildInputs(t *testing.T) {
	cases := []struct {
		name, old, new string
		build          bool
	}{
		{"branch", "branch: main", "branch: next", true},
		{"build type", "type: dockerfile, baseDirectory: apps/web, path: Dockerfile", "type: railpack, baseDirectory: apps/web", true},
		{"previews", "branch: main", "branch: main\n    previews: true", false},
		{"replicas", "port: 3000", "port: 3000\n    replicas: 3", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			sources := gitFake(f)
			applyAll(t, f, gitAppDoc, Options{})
			f.apps["web"]["image"] = "web:abc123"
			sources["web"]["repo_url"] = "https://bot:tok@git.example.com/acme/shop.git"
			f.writes = nil
			out := applyAll(t, f, strings.Replace(gitAppDoc, tc.old, tc.new, 1), Options{})
			if !out.OK() || out.Applied != 1 {
				t.Fatalf("apply = %+v", out)
			}
			if got := slices.Contains(f.writes, buildWrite); got != tc.build {
				t.Fatalf("build started = %v, want %v: %v", got, tc.build, f.writes)
			}
			if f.apps["web"]["image"] != "web:abc123" {
				t.Fatalf("the update reverted the built image to %v", f.apps["web"]["image"])
			}
			if sources["web"]["repo_url"] != "https://bot:tok@git.example.com/acme/shop.git" { //nolint:gosec // made up login, the test proves it is kept
				t.Fatal("an unchanged repository lost its saved login")
			}
		})
	}
}

func TestSourceNoDeployStartsNoBuild(t *testing.T) {
	f := newFake()
	gitFake(f)
	if out := applyAll(t, f, gitAppDoc, Options{NoDeploy: true}); !out.OK() || slices.Contains(f.writes, buildWrite) {
		t.Fatalf("writes = %v", f.writes)
	}
	c := onlyChange(t, planFor(t, f, gitAppDoc, Options{}))
	if c.Action != ActionNoop || !strings.Contains(strings.Join(c.Warnings, " "), "no built image yet") {
		t.Fatalf("change = %+v", c)
	}
}

func TestSourceRepositoryChangeIsMarkedAndHidesLogins(t *testing.T) {
	f := newFake()
	sources := gitFake(f)
	applyAll(t, f, gitAppDoc, Options{})
	sources["web"]["repo_url"] = "https://bot:tok@git.example.com/acme/old"
	c := onlyChange(t, planFor(t, f, gitAppDoc, Options{}))
	if c.Action != ActionUpdate || !strings.Contains(c.Reason, "changes the repository") {
		t.Fatalf("change = %+v", c)
	}
	for _, fc := range c.Fields {
		if strings.Contains(fc.Old+fc.New+c.Reason, "tok") {
			t.Fatalf("plan shows the saved login: %+v", c)
		}
	}
	sources["web"]["connection_id"] = "gc1"
	if c := onlyChange(t, planFor(t, f, gitAppDoc, Options{})); c.Code != CodeGitSourceRefused {
		t.Fatalf("repository change without naming the connection = %+v", c)
	}
}

func TestSourceOnImageAppIsMarked(t *testing.T) {
	f := newFake()
	gitFake(f)
	applyAll(t, f, credDoc(""), Options{})
	c := onlyChange(t, planFor(t, f, gitAppDoc, Options{}))
	if c.Action != ActionUpdate || !strings.Contains(c.Reason, "instead of the image") {
		t.Fatalf("change = %+v", c)
	}
}

func TestSourceProtectedEnvironmentSavesWithoutBuild(t *testing.T) {
	f := newFake()
	gitFake(f)
	doc := strings.Replace(gitAppDoc, "  source:", "  project: shop\n  environment: prod\n  source:", 1)
	base := "version: 1\nkind: Project\nmetadata: {name: shop}\n---\nversion: 1\nkind: Environment\nmetadata: {name: prod}\nspec: {project: shop}\n---\n"
	applyAll(t, f, base+doc, Options{})
	for _, e := range f.envs {
		e["protected"] = true
	}
	f.writes = nil
	out := applyAll(t, f, strings.Replace(doc, "branch: main", "branch: next", 1), Options{})
	if !out.OK() || slices.Contains(f.writes, buildWrite) || !strings.Contains(strings.Join(out.Results[0].Warnings, " "), "protected environment") {
		t.Fatalf("writes = %v results = %+v", f.writes, out.Results)
	}
}

func TestSourceRefusedPlansWriteNothing(t *testing.T) {
	named := strings.Replace(gitAppDoc, "branch: main", "connection: acme-git", 1)
	denied := func(AppTarget, bool) error { return errors.New("no right") }
	cases := []struct {
		name, doc, code string
		live            map[string]any
		access          SourceAccessFunc
		deny            string
	}{
		{name: "unknown connection", doc: strings.Replace(named, "acme-git", "nope", 1), code: CodeGitConnectionNotFound},
		{name: "connection of another host", doc: strings.Replace(named, "git.example.com", "evil.example.net", 1), code: CodeGitSourceRefused},
		{name: "cleartext for an https connection", doc: strings.Replace(named, "https://", "http://", 1), code: CodeGitSourceRefused},
		{name: "unreadable connections", doc: named, code: CodePermissionDenied, deny: "/api/v1/git-connections"},
		{name: "caller without the right", doc: gitAppDoc, code: CodePermissionDenied, access: denied},
		{name: "compose source", doc: gitAppDoc, code: CodeGitSourceRefused, live: map[string]any{"compose_path": "compose.yaml"}},
		{name: "several services", doc: gitAppDoc, code: CodeGitSourceRefused, live: map[string]any{"services": map[string]any{"a": map[string]any{}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			sources := gitFake(f)
			if tc.live != nil {
				applyAll(t, f, gitAppDoc, Options{})
				for k, v := range tc.live {
					sources["web"][k] = v
				}
				f.writes = nil
			}
			f.deny = func(_, path string) bool { return tc.deny != "" && path == tc.deny }
			opts := Options{SourceAccess: tc.access}
			if c := onlyChange(t, planFor(t, f, tc.doc, opts)); c.Action != ActionError || c.Code != tc.code {
				t.Fatalf("change = %+v, want code %s", c, tc.code)
			}
			if applyAll(t, f, tc.doc, opts); f.writeCount() != 0 {
				t.Fatalf("a refused plan wrote %v", f.writes)
			}
		})
	}
}

func TestSourceKnownConnectionNeedsNoList(t *testing.T) {
	f := newFake()
	gitFake(f)
	doc := strings.Replace(gitAppDoc, "branch: main", "connection: acme-git", 1)
	applyAll(t, f, doc, Options{})
	f.deny = func(_, path string) bool { return path == "/api/v1/git-connections" }
	if p := planFor(t, f, doc, Options{}); p.Pending() || p.Summary.Error > 0 {
		t.Fatalf("a read-only drift check = %+v", p.Changes)
	}
}

func TestSourceFailedBuildStartSaysWhatIsSaved(t *testing.T) {
	f := newFake()
	gitFake(f)
	f.routes = append([]fakeRoute{routeFor("POST", `/api/v1/apps/web/git-source/deploy`, func([]string, map[string]any) (any, error) {
		return nil, &StatusError{Status: http.StatusConflict, Message: "deploys are frozen"}
	})}, f.routes...)
	out := applyAll(t, f, gitAppDoc, Options{})
	if out.OK() || !strings.Contains(out.Results[0].Error, "are saved") || !strings.Contains(out.Results[0].Error, "frozen") {
		t.Fatalf("results = %+v", out.Results)
	}
}

func TestSourceValidation(t *testing.T) {
	cases := []struct{ name, old, new, want string }{
		{"token in address", "https://git", "https://bot:tok@git", "must not hold a user name or token"},
		{"file address", "https://git.example.com/acme/shop", "file:///etc", "repository must"},
		{"image build", "type: dockerfile, baseDirectory: apps/web, path: Dockerfile", "type: image, image: x", "spec.source builds with"},
		{"path outside", "path: Dockerfile", "path: ../../etc/passwd", "must stay inside the repository"},
		{"branch option", "branch: main", "branch: \"--upload-pack=x\"", "not a valid branch name"},
		{"connection over ssh", "repository: https://git.example.com/acme/shop", "connection: a\n    repository: git@git.example.com:acme/shop.git", "works over https"},
		{"unset branch variable", "branch: main", "branch: \"${{ env.BRANCH }}\"", "BRANCH is not provided"},
		{"no port", "    port: 3000\n", "", "port"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			docs, _ := ParseDocuments([]Source{{Name: "a.yaml", Data: []byte(strings.Replace(gitAppDoc, tc.old, tc.new, 1))}})
			_, issues := Build(docs, Options{})
			found := false
			for _, i := range issues {
				found = found || strings.Contains(i.Message, tc.want)
				if strings.Contains(i.Message, "tok@") {
					t.Fatalf("issue shows the token: %s", i.Message)
				}
			}
			if !found {
				t.Fatalf("want %q, got %v", tc.want, issues)
			}
		})
	}
}

func TestSourcePolicySkipsOnlyImageRules(t *testing.T) {
	f := newFake()
	gitFake(f)
	policy := func(AppPolicyInput) ([]PolicyFinding, error) {
		return []PolicyFinding{{Code: "registry", Blocking: true, AboutImage: true}, {Code: "readiness", Blocking: true}}, nil
	}
	c := onlyChange(t, planFor(t, f, gitAppDoc, Options{AppPolicy: policy}))
	if c.Action != ActionError || strings.Contains(c.Reason, "registry") || !strings.Contains(c.Reason, "readiness") {
		t.Fatalf("change = %+v", c)
	}
	if w := strings.Join(c.Warnings, " "); !strings.Contains(w, "does not check them") || !strings.Contains(w, "registry") {
		t.Fatalf("the skipped rule is not named: %q", w)
	}
}

const branchLine = "    branch: main\n"

func TestSourceFailedGateLeavesNoAutoDeploy(t *testing.T) {
	gated := strings.Replace(gitAppDoc, branchLine, branchLine+"    waitForCI: true\n", 1)
	for _, tc := range []struct {
		name string
		live map[string]any
		doc  string
	}{
		{"new source", nil, gated},
		{"repointed source", map[string]any{"repo_url": "https://git.example.com/acme/old"}, gated},
		{"moved branch", map[string]any{"branch": "old"}, gated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			sources := gitFake(f)
			if tc.live != nil {
				applyAll(t, f, gitAppDoc, Options{})
				for k, v := range tc.live {
					sources["web"][k] = v
				}
			}
			ok := f.routes
			f.routes = append([]fakeRoute{routeFor("PUT", `/api/v1/apps/web/git-source/deploy-settings`, func([]string, map[string]any) (any, error) {
				return nil, &StatusError{Status: http.StatusUnprocessableEntity, Message: "no CI access"}
			})}, ok...)
			out := applyAll(t, f, tc.doc, Options{})
			if out.OK() || sources["web"]["trigger_mode"] != "manual" || !strings.Contains(out.Results[0].Error, "trigger manual") {
				t.Fatalf("source = %v results = %+v", sources["web"], out.Results)
			}
			f.routes = ok
			if out := applyAll(t, f, strings.Replace(tc.doc, branchLine, branchLine+"    trigger: push\n", 1), Options{}); !out.OK() || sources["web"]["trigger_mode"] != "push" || sources["web"]["wait_for_ci"] != true {
				t.Fatalf("retry: source = %v results = %+v", sources["web"], out.Results)
			}
		})
	}
}

func TestSourceTriggerIsSavedLast(t *testing.T) {
	f := newFake()
	sources := gitFake(f)
	var modes []any
	f.routes = append([]fakeRoute{routeFor("PUT", `/api/v1/apps/web/git-source(\?keep_unset=true|/deploy-settings)`, func(_ []string, b map[string]any) (any, error) {
		modes = append(modes, b["trigger_mode"])
		sources["web"] = map[string]any{}
		return nil, nil
	})}, f.routes...)
	applyAll(t, f, strings.Replace(gitAppDoc, branchLine, branchLine+"    trigger: release\n    waitForCI: true\n", 1), Options{})
	if !slices.Equal(modes, []any{"manual", nil, "release"}) {
		t.Fatalf("trigger modes per write = %v", modes)
	}
}

func TestSourceWaitForCIRefusedInPlan(t *testing.T) {
	gated := strings.Replace(gitAppDoc, branchLine, branchLine+"    waitForCI: true\n", 1)
	const repo = "https://git.example.com/acme/shop"
	for _, tc := range []struct {
		name, doc string
		gate      CIGateFunc
	}{
		{"cleartext", strings.Replace(gated, repo, "http://git.example.com/acme/shop", 1), nil},
		{"ssh", strings.Replace(gated, repo, "git@git.example.com:acme/shop.git", 1), nil},
		{"provider without a reader", gated, func(string, string) error { return errors.New("no reader") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			gitFake(f)
			out := applyAll(t, f, tc.doc, Options{CIGate: tc.gate})
			if c := onlyChange(t, out.Plan); c.Code != CodeGitSourceRefused || f.writeCount() != 0 {
				t.Fatalf("change = %+v writes = %v", c, f.writes)
			}
		})
	}
}

func TestSourceWeakeningsAreMarkedAndReported(t *testing.T) {
	for _, tc := range []struct {
		name string
		live map[string]any
		doc  string
		want string
	}{
		{"wait for CI off", map[string]any{"wait_for_ci": true}, branchLine + "    waitForCI: false\n", "no longer wait for CI"},
		{"check dropped", map[string]any{"wait_for_ci": true, "ci_required_checks": []any{"test", "lint"}}, branchLine + "    requiredChecks: [test]\n", "fewer CI checks"},
		{"only some checks named", map[string]any{"wait_for_ci": true}, branchLine + "    requiredChecks: [test]\n", "fewer CI checks"},
		{"previews on", nil, branchLine + "    previews: true\n", "preview deploys"},
		{"trigger", map[string]any{"trigger_mode": "manual"}, branchLine + "    trigger: push\n", "trigger from manual to push"},
		{"branches", nil, branchLine + "    branches: [main, \"release/*\"]\n", "more branches"},
		{"negation dropped", map[string]any{"branch_pattern": "*\n!wip"}, branchLine + "    branches: [\"*\"]\n", "more branches"},
		{"tags cleared", map[string]any{"tag_pattern": "v*"}, branchLine + "    tags: []\n", "more tags"},
		{"branch", nil, "    branch: next\n", "branch from main to next"},
		{"connection", nil, branchLine + "    connection: acme-git\n", "connection from none to acme-git"},
		{"repository", map[string]any{"repo_url": "https://git.example.com/acme/old"}, branchLine, "changes the repository"},
		{"gate added", nil, branchLine + "    waitForCI: true\n    branches: [main]\n", ""},
		{"trigger off", nil, branchLine + "    trigger: manual\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			sources := gitFake(f)
			applyAll(t, f, gitAppDoc, Options{})
			for k, v := range tc.live {
				sources["web"][k] = v
			}
			out := applyAll(t, f, strings.Replace(gitAppDoc, branchLine, tc.doc, 1), Options{})
			c, got := onlyChange(t, out.Plan), strings.Join(out.Results[0].Weakened, "; ")
			if !out.OK() || c.Action != ActionUpdate {
				t.Fatalf("results = %+v", out.Results)
			}
			if tc.want == "" {
				if got != "" || c.Reason != "" {
					t.Fatalf("a stricter change is marked: %q %q", c.Reason, got)
				}
				return
			}
			if !strings.HasPrefix(c.Reason, DeployWeakenReason) || !strings.Contains(c.Reason, tc.want) || !strings.Contains(got, tc.want) {
				t.Fatalf("reason = %q weakened = %q, want %q", c.Reason, got, tc.want)
			}
		})
	}
}

func TestSourceLaterFailureKeepsTheBuildVisible(t *testing.T) {
	f := newFake()
	gitFake(f)
	applyAll(t, f, gitAppDoc, Options{})
	f.routes = append([]fakeRoute{routeFor("PUT", `/api/v1/apps/web`, func([]string, map[string]any) (any, error) {
		return nil, &StatusError{Status: http.StatusConflict, Message: "port taken"}
	})}, f.routes...)
	out := applyAll(t, f, strings.Replace(gitAppDoc, "branch: main", "branch: next", 1), Options{})
	if out.OK() || !strings.Contains(out.Results[0].Error, "port taken") || !strings.Contains(out.Results[0].Error, "git-source deploy web") {
		t.Fatalf("results = %+v", out.Results)
	}
}
