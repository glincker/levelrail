package iac

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type domainFake struct {
	*fakeCP
	sections map[string]map[string]any
	reads    []string
}

func (f *domainFake) Do(ctx context.Context, method, path string, body, out any) error {
	if !strings.Contains(path, "/domains/") {
		return f.fakeCP.Do(ctx, method, path, body, out)
	}
	var v any = map[string]any{}
	switch method {
	case "GET":
		f.reads = append(f.reads, path)
		if s, ok := f.sections[path]; ok {
			v = s
		}
	case "DELETE":
		delete(f.sections, path)
	default:
		var in map[string]any
		raw, _ := json.Marshal(body)
		_ = json.Unmarshal(raw, &in)
		f.writes = append(f.writes, method+" "+path)
		switch {
		case strings.HasSuffix(path, "/redirect"):
			in["enabled"] = true
			f.sections[path] = in
		case strings.HasSuffix(path, "/redirects"):
			f.sections[path] = map[string]any{"configured": true, "settings": in}
		default:
			f.sections[path] = map[string]any{"configured": true, "spec": in}
		}
	}
	if out == nil {
		return nil
	}
	return remarshal(v, out)
}

const domainDocApp = `version: 1
kind: App
metadata: {name: web}
spec:
  service:
    build: {type: image, image: "nginx:1.27"}
    port: 80
---
version: 1
kind: Domain
metadata: {name: www.example.com}
spec:
  app: web
`

const domainSectionsYAML = `  redirects: {forceHttps: true, forceHttpsStatus: 308, trailingSlash: remove, lowercaseHost: true}
  headers:
    response: [{set: X-Frame-Options, value: DENY}]
    request: [{remove: X-Debug}]
`

func TestDomainSectionsApplyAndRoundTrip(t *testing.T) {
	ctx := context.Background()
	f := &domainFake{fakeCP: newFake(), sections: map[string]map[string]any{}}
	res := mustBuild(t, domainDocApp+domainSectionsYAML, Options{})
	out, err := Apply(ctx, f, res, Options{}, "")
	if err != nil || !out.OK() {
		t.Fatalf("apply: %v %+v", err, out.Results)
	}
	writes := strings.Join(f.writes, "\n")
	app := strings.Index(writes, "/api/v1/apps")
	hdr := strings.Index(writes, "/domains/www.example.com/headers")
	if app < 0 || hdr < app {
		t.Fatalf("order: %s", writes)
	}
	st, err := Load(ctx, f, res, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if p := PlanFor(st, res, Options{}); p.Pending() {
		t.Fatalf("second plan pending: %+v", p.Changes)
	}

	exp, err := Export(ctx, f, ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var files []Source
	for _, x := range exp.Files {
		files = append(files, Source{Name: x.Name, Data: []byte(x.Content)})
	}
	parsed, issues := ParseDocuments(files)
	if len(issues) > 0 {
		t.Fatal(issues)
	}
	exported, issues := Build(parsed, Options{})
	if len(issues) > 0 {
		t.Fatal(issues)
	}
	st, err = Load(ctx, f, exported, Options{})
	if err != nil {
		t.Fatal(err)
	}
	p := PlanFor(st, exported, Options{})
	found := false
	for _, c := range p.Changes {
		if c.Kind == KindDomain {
			found = c.Action == ActionNoop
		}
	}
	if !found {
		t.Fatalf("export plan: %+v", p.Changes)
	}

	f.reads = nil
	bare := mustBuild(t, domainDocApp, Options{})
	st, err = Load(ctx, f, bare, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if p := PlanFor(st, bare, Options{}); p.Pending() || len(f.reads) != 0 {
		t.Fatalf("unmanaged: %+v reads %v", p.Changes, f.reads)
	}

	clearing := mustBuild(t, domainDocApp+"  headers: {clear: true}\n  redirect: {clear: true}\n", Options{})
	if out, err = Apply(ctx, f, clearing, Options{}, ""); err != nil || !out.OK() || out.Applied != 1 {
		t.Fatalf("clear: %v %+v", err, out.Results)
	}
	if _, ok := f.sections["/api/v1/apps/web/domains/www.example.com/headers"]; ok {
		t.Fatal("headers not cleared")
	}
}

func TestDomainSectionsRefused(t *testing.T) {
	for name, extra := range map[string]string{ //nolint:gosec // invalid fixtures, not real credentials
		"auth header":       "  headers: {request: [{set: Authorization, value: Basic abc}]}\n",
		"two ops":           "  headers: {response: [{set: A, add: B, value: c}]}\n",
		"clear mixed":       "  redirects: {clear: true, forceHttps: true}\n",
		"redirect userinfo": "  redirect: {to: \"https://u:p@example.org\"}\n",
		"tls key":           "  tls: {key: abc}\n",
		"split header":      "  headers: {response: [{set: X-A, value: \"a\\r\\nb\"}]}\n",
	} {
		parsed, issues := ParseDocuments([]Source{{Name: "a.yaml", Data: []byte(domainDocApp + extra)}})
		if len(issues) == 0 {
			_, issues = Build(parsed, Options{})
		}
		if len(issues) == 0 {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestDomainPlanHidesSecretRedirectTarget(t *testing.T) {
	canary := "https://user:" + "hunter2value" + "@old.example.com/"
	for _, c := range flatChanges(sectionRedirect, map[string]any{"to": canary}, map[string]any{"to": "https://new.example.com/"}) {
		if c.Old != "(hidden)" || c.New != "https://new.example.com/" {
			t.Fatalf("change = %+v", c)
		}
	}
	rules := showDomainValue([]any{map[string]any{"from": "/a", "to": canary}})
	if strings.Contains(rules, "hunter2value") {
		t.Fatalf("rules = %s", rules)
	}
	if got := hideTarget("https://old.example.com/?token=" + "hunter2value"); got != "(hidden)" {
		t.Fatalf("query target = %v", got)
	}
}
