package iac

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const edgeHost = "/api/v1/apps/web/domains/www.example.com/"

// edgeFake answers every domain section the way the control plane does.
type edgeFake struct {
	*domainFake
	sent map[string]map[string]any
}

func newEdgeFake() *edgeFake {
	return &edgeFake{domainFake: &domainFake{fakeCP: newFake(), sections: map[string]map[string]any{}}, sent: map[string]map[string]any{}}
}

func (f *edgeFake) Do(ctx context.Context, method, path string, body, out any) error {
	bare, query, _ := strings.Cut(path, "?")
	section := bare[strings.LastIndex(bare, "/")+1:]
	if !strings.Contains(path, "/domains/") || method == http.MethodGet {
		return f.domainFake.Do(ctx, method, path, body, out)
	}
	var in map[string]any
	raw, _ := json.Marshal(body)
	_ = json.Unmarshal(raw, &in)
	switch {
	case method == http.MethodDelete && query != "":
		code := strings.TrimPrefix(query, "status_code=")
		pages, _ := f.sections[bare]["pages"].([]any)
		f.sections[bare]["pages"] = slices.DeleteFunc(pages, func(p any) bool {
			return code == showDomainValue(p.(map[string]any)["status_code"])
		})
	case method == http.MethodDelete:
		delete(f.sections, bare)
	default:
		f.sent[section] = in
		switch section {
		case "limits", "tuning", "auth-gate":
			in["configured"] = true
		case "error-pages":
			pages, _ := f.sections[bare]["pages"].([]any)
			pages = slices.DeleteFunc(pages, func(p any) bool { return p.(map[string]any)["status_code"] == in["status_code"] })
			in = map[string]any{"pages": append(pages, in)}
		case "auth":
			in = map[string]any{"enabled": true, "username": in["username"], "has_password": true}
		case "tls-cert":
			in = map[string]any{"enabled": true}
		case "waf", "search-visibility":
		default:
			return f.domainFake.Do(ctx, method, path, body, out)
		}
		f.sections[bare] = in
	}
	f.writes = append(f.writes, method+" "+path)
	return nil
}

const apiAppDoc = `version: 1
kind: App
metadata: {name: api}
spec:
  service:
    build: {type: image, image: "nginx:1.27"}
    port: 80
---
`

const edgeYAML = `  accessGate: {provider: builtin, allow: [{kind: user, subject: ops@example.com}, {kind: role, subject: admin}]}
  basicAuth: {username: ops, password: {secretRef: SITE_LOGIN}}
  firewall: {mode: block, rateLimitRps: 20, rateLimitBurst: 40}
  shield: {enabled: true, ratePerMinute: 300, blockBots: true, allow: [192.0.2.0/24]}
  geo: {mode: deny, countries: [zz-placeholder], action: block}
  tls: {mode: custom, certificate: {secretRef: SITE_CERT}, key: {secretRef: SITE_KEY}}
  limits: {maxBodyBytes: 104857600, readTimeoutSeconds: 30}
  tuning: {preset: websocket, websocket: true, streamTimeoutSeconds: 60}
  cache: {enabled: true, rules: [{match: {kind: prefix, path: /static}, ttlSeconds: 60, vary: [Accept]}]}
  routes:
    rules:
      - {name: api, match: {kind: prefix, path: /api, methods: [GET]}, action: app, app: api, host: preserve, websocket: true, stripPrefix: true}
      - {match: {kind: exact, path: /old}, action: redirect, url: "https://example.org/new", redirectStatus: 308}
  errorPages: {pages: [{statusCode: 503, body: "<p>down</p>"}, {statusCode: 502, body: "<p>bad</p>"}]}
  noindex: true
`

func edgeOptions() Options {
	return Options{
		CanWriteApp: func(string) bool { return true },
		Secrets:     map[string]string{"SITE_LOGIN": "login-canary", "SITE_CERT": "cert-canary", "SITE_KEY": "key-canary"},
	}
}

func edgeDoc(extra string) string {
	return apiAppDoc + domainDocApp + strings.ReplaceAll(extra, "zz-placeholder", "fr, BE")
}

func applyEdge(t *testing.T, f Doer, extra string, opts Options, weaken bool) ApplyResult {
	t.Helper()
	ctx := context.Background()
	if weaken {
		ctx = WithAllowWeaken(ctx)
	}
	out, err := Apply(ctx, f, mustBuild(t, edgeDoc(extra), opts), opts, "")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	return out
}

func domainChange(t *testing.T, changes []Change) Change {
	t.Helper()
	i := slices.IndexFunc(changes, func(c Change) bool { return c.Kind == KindDomain })
	if i < 0 {
		t.Fatalf("no Domain in %+v", changes)
	}
	return changes[i]
}

func planEdge(t *testing.T, f Doer, extra string, opts Options, weaken bool) Change {
	t.Helper()
	ctx := context.Background()
	if weaken {
		ctx = WithAllowWeaken(ctx)
	}
	res := mustBuild(t, edgeDoc(extra), opts)
	st, err := Load(ctx, f, res, opts)
	if err != nil {
		t.Fatal(err)
	}
	return domainChange(t, PlanFor(st, res, opts).Changes)
}

func TestDomainEdgeRoundTrip(t *testing.T) {
	f := newEdgeFake()
	first := planEdge(t, newEdgeFake(), edgeYAML, edgeOptions(), false)
	if raw, _ := json.Marshal(first); strings.Contains(string(raw), "canary") || strings.Contains(string(raw), "<p>down") {
		t.Fatalf("plan shows a value: %s", raw)
	}
	if out := applyEdge(t, f, edgeYAML, edgeOptions(), false); !out.OK() {
		t.Fatalf("apply: %+v", out.Results)
	}
	if f.sent["auth"]["password"] != "login-canary" || f.sent["tls-cert"]["cert"] != "cert-canary" || f.sent["tls-cert"]["key"] != "key-canary" {
		t.Fatalf("secrets were not sent: %v %v", f.sent["auth"], f.sent["tls-cert"])
	}
	if _, spelled := f.sent["forwarders"]["rules"].([]any)[0].(map[string]any)["strip_prefix"]; !spelled {
		t.Fatalf("routes were not sent with API names: %v", f.sent["forwarders"])
	}
	gate, route := slices.Index(f.writes, "PUT "+edgeHost+"auth-gate"), slices.Index(f.writes, "PUT "+edgeHost+"forwarders")
	if gate < 0 || route < gate {
		t.Fatalf("protection must be written before routes: %v", f.writes)
	}
	noValues := Options{CanWriteApp: edgeOptions().CanWriteApp}
	if c := planEdge(t, f, edgeYAML, noValues, false); c.Action != ActionNoop {
		t.Fatalf("second plan: %+v", c)
	}

	// The API answers stored ids next to a readable label.
	allow := f.sections[edgeHost+"auth-gate"]["allow"].([]any)
	allow[0] = map[string]any{"kind": "user", "subject": "user_1", "label": "OPS@example.com"}
	if c := planEdge(t, f, edgeYAML, noValues, false); c.Action != ActionNoop {
		t.Fatalf("a label must match: %+v", c)
	}

	exp, err := Export(context.Background(), f, ExportOptions{App: "web", Domain: "www.example.com"})
	if err != nil || len(exp.Files) != 1 {
		t.Fatalf("export: %v %+v", err, exp)
	}
	text := exp.Files[0].Content
	for _, section := range edgeSections {
		if !strings.Contains(text, section.name+":") {
			t.Errorf("export misses %s:\n%s", section.name, text)
		}
	}
	if !strings.Contains(text, "104857600") || strings.Contains(text, "canary") {
		t.Fatalf("export text:\n%s", text)
	}
	exported := mustBuild(t, apiAppDoc+strings.Split(domainDocApp, "---\n")[0]+"---\n"+text, noValues)
	st, err := Load(context.Background(), f, exported, noValues)
	if err != nil {
		t.Fatal(err)
	}
	if c := domainChange(t, PlanFor(st, exported, noValues).Changes); c.Action != ActionNoop {
		t.Fatalf("exported document is not a noop: %+v", c)
	}

	portable, err := Export(context.Background(), f, ExportOptions{App: "web", Domain: "www.example.com", Portable: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, local := range []string{"accessGate:", "basicAuth:", "tls:"} {
		if strings.Contains(portable.Files[0].Content, local) {
			t.Errorf("portable export holds %s", local)
		}
	}
}

func isDomainWeaken(c Change) bool { return strings.HasPrefix(c.Reason, DomainWeakenReason) }

func TestDomainEdgeWeakeningNeedsApproval(t *testing.T) {
	f := newEdgeFake()
	if out := applyEdge(t, f, edgeYAML, edgeOptions(), false); !out.OK() {
		t.Fatalf("apply: %+v", out.Results)
	}
	for name, extra := range map[string]string{
		"gate cleared":    "  accessGate: {clear: true}\n",
		"gate widened":    "  accessGate: {provider: builtin, allow: [{kind: user, subject: ops@example.com}, {kind: role, subject: admin}, {kind: team, subject: all}]}\n",
		"gate moved":      "  accessGate: {provider: external, authUrl: \"https://auth.example.org\"}\n",
		"login cleared":   "  basicAuth: {clear: true}\n",
		"firewall detect": "  firewall: {mode: detect, rateLimitRps: 20, rateLimitBurst: 40}\n",
		"rate raised":     "  firewall: {mode: block, rateLimitRps: 200, rateLimitBurst: 40}\n",
		"shield off":      "  shield: {enabled: false}\n",
		"shield exempt":   "  shield: {enabled: true, ratePerMinute: 300, blockBots: true, allow: [192.0.2.0/24, 198.51.100.0/24]}\n",
		"country freed":   "  geo: {mode: deny, countries: [FR], action: block}\n",
	} {
		if c := planEdge(t, f, extra, edgeOptions(), false); c.Action != ActionError || !strings.Contains(c.Reason, "allow_weaken") {
			t.Errorf("%s without approval: %+v", name, c)
		}
		if c := planEdge(t, f, extra, edgeOptions(), true); !isDomainWeaken(c) {
			t.Errorf("%s with approval: %+v", name, c)
		}
	}
	for name, extra := range map[string]string{
		"rate lowered": "  firewall: {mode: block, rateLimitRps: 10, rateLimitBurst: 10}\n",
		"gate reduced": "  accessGate: {provider: builtin, allow: [{kind: role, subject: admin}]}\n",
		"pages":        "  errorPages: {clear: true}\n",
	} {
		if c := planEdge(t, f, extra, edgeOptions(), false); c.Action != ActionUpdate || isDomainWeaken(c) {
			t.Errorf("%s: %+v", name, c)
		}
	}
}

func TestDomainEdgeUnattachedHostKeepsLeftoverProtection(t *testing.T) {
	f := newEdgeFake()
	f.sections[edgeHost+"waf"] = map[string]any{"waf_enabled": true, "waf_mode": "block"}
	out := applyEdge(t, f, "  firewall: {mode: detect}\n", edgeOptions(), false)
	if out.OK() || f.sections[edgeHost+"waf"]["waf_mode"] != "block" {
		t.Fatalf("leftover protection was loosened: %+v", out.Results)
	}
}

func TestDomainEdgeKeepsAttackMode(t *testing.T) {
	f := newEdgeFake()
	applyEdge(t, f, "  shield: {enabled: true, ratePerMinute: 300}\n", edgeOptions(), false)
	spec := f.sections[edgeHost+"shield"]["spec"].(map[string]any)
	spec["under_attack_until"] = "2030-01-01T00:00:00Z"
	applyEdge(t, f, "  shield: {enabled: true, ratePerMinute: 100}\n", edgeOptions(), false)
	if got := f.sections[edgeHost+"shield"]["spec"].(map[string]any)["under_attack_until"]; got != "2030-01-01T00:00:00Z" {
		t.Fatalf("attack mode ended: %v", got)
	}
}

func TestDomainRouteTargets(t *testing.T) {
	routes := func(rule string) string {
		return "  routes: {rules: [{match: {kind: prefix, path: /x}, " + rule + "}]}\n"
	}
	toAPI := routes("action: app, app: api")
	denyAPI := edgeOptions()
	denyAPI.CanWriteApp = func(app string) bool { return app != "api" }
	noCaller := edgeOptions()
	noCaller.CanWriteApp = nil

	for name, tc := range map[string]struct {
		extra   string
		opts    Options
		project string
		want    string
	}{
		"other project":  {extra: toAPI, opts: edgeOptions(), project: "p-other", want: "same project"},
		"unwritable":     {extra: toAPI, opts: denyAPI, want: "may not change route target"},
		"missing app":    {extra: routes("action: app, app: ghost"), opts: edgeOptions(), want: "does not exist"},
		"metadata":       {extra: routes("action: url, url: \"http://169.254.169.254/latest\""), opts: edgeOptions(), want: "metadata address"},
		"loopback":       {extra: routes("action: url, url: \"http://127.0.0.1:8080\""), opts: edgeOptions(), want: "loopback"},
		"private":        {extra: routes("action: url, url: \"http://10.0.0.5\""), opts: edgeOptions(), want: "private"},
		"unknown caller": {extra: toAPI, opts: noCaller},
	} {
		t.Run(name, func(t *testing.T) {
			f := newEdgeFake()
			if out := applyEdge(t, f, "", tc.opts, false); !out.OK() {
				t.Fatalf("seed: %+v", out.Results)
			}
			if tc.project != "" {
				f.apps["api"]["project_id"] = tc.project
			}
			if c := planEdge(t, f, tc.extra, tc.opts, false); tc.want != "" && (c.Action != ActionError || !strings.Contains(c.Reason, tc.want)) {
				t.Fatalf("plan = %+v, want %q", c, tc.want)
			}
			if out := applyEdge(t, f, tc.extra, tc.opts, false); out.OK() {
				t.Fatalf("applied: %+v", out.Results)
			}
			if len(f.sections) != 0 {
				t.Fatalf("a refused rule was written: %v", f.sections)
			}
		})
	}
}

func TestDomainEdgeSecretsAndRoot(t *testing.T) {
	login := "  basicAuth: {username: ops, password: {secretRef: SITE_LOGIN}}\n"
	if c := planEdge(t, newEdgeFake(), login, Options{}, false); c.Code != CodeRefSecretMissing {
		t.Fatalf("missing value: %+v", c)
	}
	below := edgeOptions()
	below.BelowRoot = true
	if c := planEdge(t, newEdgeFake(), login, below, false); c.Code != CodePermissionDenied {
		t.Fatalf("below root: %+v", c)
	}
	half := edgeOptions()
	delete(half.Secrets, "SITE_KEY")
	pair := "  tls: {mode: custom, certificate: {secretRef: SITE_CERT}, key: {secretRef: SITE_KEY}}\n"
	if c := planEdge(t, newEdgeFake(), pair, half, false); c.Code != CodeRefSecretMissing {
		t.Fatalf("half a pair: %+v", c)
	}
}

func TestDomainEdgeRefused(t *testing.T) {
	for name, extra := range map[string]string{ //nolint:gosec // invalid fixtures, not real credentials
		"raw config":        "  rawConfig: \"respond ok\"\n",
		"unknown field":     "  limits: {maxHeaderBytes: 5}\n",
		"plain password":    "  basicAuth: {username: ops, password: hunter2value}\n",
		"clear mixed":       "  firewall: {clear: true, mode: block}\n",
		"empty limits":      "  limits: {maxBodyBytes: 0}\n",
		"tiny body limit":   "  limits: {maxBodyBytes: 1024}\n",
		"half a pair":       "  tls: {mode: custom, certificate: {secretRef: C}}\n",
		"auto with key":     "  tls: {mode: auto, key: {secretRef: K}}\n",
		"gate userinfo":     "  accessGate: {provider: external, authUrl: \"https://u:p@auth.example.org\"}\n",
		"gate rules":        "  accessGate: {provider: external, authUrl: \"https://auth.example.org\", allow: [{kind: user, subject: a}]}\n",
		"attack mode":       "  shield: {enabled: true, ratePerMinute: 5, underAttackUntil: \"2030-01-01T00:00:00Z\"}\n",
		"bad country":       "  geo: {mode: deny, countries: [XX1], action: block}\n",
		"credential header": "  routes: {rules: [{match: {kind: prefix, path: /x, headers: [{name: Authorization, value: abc}]}, action: app, app: web}]}\n",
		"page twice":        "  errorPages: {pages: [{statusCode: 503, body: a}, {statusCode: 503, body: b}]}\n",
		"tuning conflict":   "  tuning: {compression: true, websocket: true}\n",
	} {
		parsed, issues := ParseDocuments([]Source{{Name: "a.yaml", Data: []byte(domainDocApp + extra)}})
		if len(issues) == 0 {
			_, issues = Build(parsed, Options{})
		}
		if len(issues) == 0 {
			t.Errorf("%s: accepted", name)
		}
	}
	doc := domainDocApp + "  routes:\n    rules:\n      - {match: {kind: prefix, path: /a}, action: app, app: web}\n      - {match: {kind: prefix, path: b}, action: app, app: web}\n"
	parsed, _ := ParseDocuments([]Source{{Name: "a.yaml", Data: []byte(doc)}})
	_, issues := Build(parsed, Options{})
	if want := strings.Count(doc, "\n"); len(issues) != 1 || issues[0].Line != want {
		t.Fatalf("issue line = %+v, want %d", issues, want)
	}
}
