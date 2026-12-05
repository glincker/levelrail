package iac

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func egressDoc(egress string) string {
	return "version: 1\nkind: App\nmetadata: {name: web}\nspec:\n  service:\n    build: {type: image, image: nginx:1}\n    port: 80\n" + egress
}

const egressTwo = "    egress:\n      mode: allowlist\n      allow:\n        - {host: api.example.com, port: 443}\n        - {host: db.example.com, port: 8000, port_end: 8100}\n"

func TestAppEgressCreateAddNoopAndUnmanaged(t *testing.T) {
	f := newFake()
	if out := applyAll(t, f, egressDoc(egressTwo), Options{}); out.Failed != 0 {
		t.Fatalf("%+v", out)
	}
	if f.apps["web"]["egress"] == nil {
		t.Fatalf("create must carry the policy in the create body: %+v", f.apps["web"])
	}
	for _, src := range []string{egressDoc(egressTwo), egressDoc("")} {
		if p := planFor(t, f, src, Options{}); p.Summary.Noop != 1 {
			t.Fatalf("want noop: %+v", p.Changes)
		}
	}
}

func TestAppEgressWeakeningNeedsAllowWeaken(t *testing.T) {
	cases := map[string]string{
		"cleared": "    egress: {mode: open}\n",
		"widened": "    egress:\n      mode: allowlist\n      allow:\n        - {host: db.example.com, port: 8000, port_end: 8101}\n",
		"added":   "    egress:\n      mode: allowlist\n      allow:\n        - {host: other.example.com, port: 443}\n",
	}
	for name, egress := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake()
			applyAll(t, f, egressDoc(egressTwo), Options{})
			p := planFor(t, f, egressDoc(egress), Options{})
			if p.Summary.Error != 1 || !strings.Contains(p.Changes[0].Reason, "allow_weaken") {
				t.Fatalf("%+v", p.Changes)
			}
			res := mustBuild(t, egressDoc(egress), Options{})
			st, err := Load(WithAllowWeaken(context.Background()), f, res, Options{})
			if err != nil {
				t.Fatal(err)
			}
			if p := PlanFor(st, res, Options{}); p.Summary.Update != 1 || !IsEgressWeaken(p.Changes[0]) {
				t.Fatalf("%+v", p.Changes)
			}
		})
	}
}

func TestAppEgressNarrowingAppliesBeforeAppWrite(t *testing.T) {
	f := newFake()
	applyAll(t, f, egressDoc(egressTwo), Options{})
	f.writes = nil
	narrow := strings.Replace(egressDoc("    egress:\n      mode: allowlist\n      allow:\n        - {host: db.example.com, port: 8010, port_end: 8020}\n"), "nginx:1", "nginx:2", 1)
	if out := applyAll(t, f, narrow, Options{NoDeploy: true}); out.Failed != 0 {
		t.Fatalf("%+v", out)
	}
	pol := slices.IndexFunc(f.writes, func(w string) bool { return strings.Contains(w, "/egress-policy") })
	app := slices.IndexFunc(f.writes, func(w string) bool { return strings.HasSuffix(w, "/api/v1/apps/web") })
	if pol < 0 || app < 0 || pol > app {
		t.Fatalf("policy must be written first: %v", f.writes)
	}
}

func TestAppEgressBuildRejectsBadForms(t *testing.T) {
	for _, egress := range []string{
		"    egress: {mode: allowlist}\n",
		"    egress: {mode: open, allow: [{host: a.example.com, port: 1}]}\n",
		"    egress: {mode: allowlist, allow: [{host: a.example.com, port: 90, port_end: 80}]}\n",
	} {
		docs, issues := ParseDocuments([]Source{{Name: "a.yaml", Data: []byte(egressDoc(egress))}})
		if len(issues) == 0 {
			_, issues = Build(docs, Options{})
		}
		if len(issues) == 0 {
			t.Fatalf("must be rejected: %s", egress)
		}
	}
}
