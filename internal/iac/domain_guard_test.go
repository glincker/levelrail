package iac

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// hookedFake runs hook before every call; an error from it is the answer.
type hookedFake struct {
	*edgeFake
	hook func(ctx context.Context, method, path string, body any) error
}

func (f *hookedFake) Do(ctx context.Context, method, path string, body, out any) error {
	if f.hook != nil {
		if err := f.hook(ctx, method, path, body); err != nil {
			return err
		}
	}
	return f.edgeFake.Do(ctx, method, path, body, out)
}

func refuseWrites(section string) func(context.Context, string, string, any) error {
	return func(_ context.Context, method, path string, _ any) error {
		if method != http.MethodGet && strings.HasSuffix(path, "/"+section) {
			return &StatusError{Status: http.StatusInternalServerError, Message: "boom"}
		}
		return nil
	}
}

func TestNewHostIsNotServedWithoutItsProtections(t *testing.T) {
	const extra = "  firewall: {mode: block}\n  routes: {rules: [{match: {kind: prefix, path: /x}, action: app, app: web}]}\n"
	for name, tc := range map[string]struct {
		fail     string
		attached bool
	}{
		"all stored":        {fail: "none", attached: true},
		"protection failed": {fail: "waf"},
		"route failed":      {fail: "forwarders", attached: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := &hookedFake{edgeFake: newEdgeFake()}
			refuse := refuseWrites(tc.fail)
			f.hook = func(ctx context.Context, method, path string, body any) error {
				if app, _ := body.(map[string]any); method == http.MethodPost && path == "/api/v1/apps" && app["name"] == "web" {
					if app["domains"] != nil || !AutoDomainOff(ctx) {
						t.Errorf("app created with a public host: %v", app["domains"])
					}
				}
				return refuse(ctx, method, path, body)
			}
			out := applyEdge(t, f, extra, edgeOptions(), false)
			if out.OK() != (tc.fail == "none") {
				t.Fatalf("results: %+v", out.Results)
			}
			if got := slices.Contains(stringList(f.apps["web"]["domains"]), "www.example.com"); got != tc.attached {
				t.Fatalf("attached = %v, want %v", got, tc.attached)
			}
		})
	}
}

func TestDomainRefusesLooseningThePlanDidNotShow(t *testing.T) {
	f := &hookedFake{edgeFake: newEdgeFake()}
	if out := applyEdge(t, f, "  firewall: {mode: detect}\n", edgeOptions(), false); !out.OK() {
		t.Fatalf("seed: %+v", out.Results)
	}
	reads := 0
	f.hook = func(_ context.Context, method, path string, _ any) error {
		if method == http.MethodGet && strings.HasSuffix(path, "/waf") {
			if reads++; reads == 2 {
				f.sections[edgeHost+"waf"]["waf_mode"] = "block"
			}
		}
		return nil
	}
	out := applyEdge(t, f, "  firewall: {mode: detect, rateLimitRps: 20}\n", edgeOptions(), true)
	if out.OK() || f.sections[edgeHost+"waf"]["waf_mode"] != "block" {
		t.Fatalf("a protection set after the plan was loosened: %+v", out.Results)
	}
}

func TestDomainPartialWeakening(t *testing.T) {
	const seed = "  firewall: {mode: block}\n  shield: {enabled: true, ratePerMinute: 300}\n  geo: {mode: deny, countries: [FR], action: block}\n"
	for name, tc := range map[string]struct {
		extra, fail  string
		firewallKept bool
		weakened     []string
	}{
		"tightening fails before a clear": {
			extra: "  firewall: {clear: true}\n  shield: {enabled: true, ratePerMinute: 100}\n", fail: "shield", firewallKept: true,
		},
		"second clear fails": {
			extra: "  firewall: {clear: true}\n  geo: {clear: true}\n", fail: "geo", weakened: []string{"the firewall and rate limit are removed"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := &hookedFake{edgeFake: newEdgeFake()}
			if out := applyEdge(t, f, seed, edgeOptions(), false); !out.OK() {
				t.Fatalf("seed: %+v", out.Results)
			}
			f.hook = refuseWrites(tc.fail)
			out := applyEdge(t, f, tc.extra, edgeOptions(), true)
			i := slices.IndexFunc(out.Results, func(r ItemResult) bool { return r.Kind == KindDomain })
			if i < 0 || out.Results[i].Status != StatusFailed || !slices.Equal(out.Results[i].Weakened, tc.weakened) {
				t.Fatalf("results: %+v", out.Results)
			}
			if _, kept := f.sections[edgeHost+"waf"]; kept != tc.firewallKept {
				t.Fatalf("firewall kept = %v", kept)
			}
		})
	}
}

func TestDomainLooseningOfLimitsHeadersAndRedirects(t *testing.T) {
	const (
		limits = "  limits: {maxBodyBytes: 2097152, readTimeoutSeconds: 30}\n"
		sec    = "  headers: {security: {hsts: true, contentTypeOptions: true, frameOptions: DENY}}\n"
		cors   = "  headers: {cors: {origins: [\"https://a.example.org\"], methods: [GET], headers: [X-A]}}\n"
		https  = "  redirects: {forceHttps: true}\n"
	)
	for name, tc := range map[string]struct {
		seed, next string
		weak       bool
	}{
		"limit raised":       {limits, "  limits: {maxBodyBytes: 4194304, readTimeoutSeconds: 30}\n", true},
		"limit dropped":      {limits, "  limits: {maxBodyBytes: 2097152}\n", true},
		"limits cleared":     {limits, "  limits: {clear: true}\n", true},
		"limit lowered":      {limits, "  limits: {maxBodyBytes: 1048576, readTimeoutSeconds: 30}\n", false},
		"preset removed":     {sec, "  headers: {hideServer: true}\n", true},
		"headers cleared":    {sec, "  headers: {clear: true}\n", true},
		"framing relaxed":    {sec, "  headers: {security: {hsts: true, contentTypeOptions: true, frameOptions: SAMEORIGIN}}\n", true},
		"hsts shortened":     {sec, "  headers: {security: {hsts: true, hstsMaxAge: 60, contentTypeOptions: true, frameOptions: DENY}}\n", true},
		"preset extended":    {sec, "  headers: {security: {hsts: true, contentTypeOptions: true, frameOptions: DENY, referrerPolicy: no-referrer}}\n", false},
		"origin added":       {cors, "  headers: {cors: {origins: [\"https://a.example.org\", \"https://b.example.org\"], methods: [GET], headers: [X-A]}}\n", true},
		"methods defaulted":  {cors, "  headers: {cors: {origins: [\"https://a.example.org\"], headers: [X-A]}}\n", true},
		"any request header": {cors, "  headers: {cors: {origins: [\"https://a.example.org\"], methods: [GET]}}\n", true},
		"credentials on":     {cors, "  headers: {cors: {origins: [\"https://a.example.org\"], methods: [GET], headers: [X-A], credentials: true}}\n", true},
		"cors removed":       {cors, "  headers: {clear: true}\n", false},
		"https off":          {https, "  redirects: {lowercaseHost: true}\n", true},
		"https cleared":      {https, "  redirects: {clear: true}\n", true},
		"https kept":         {https, "  redirects: {forceHttps: true, lowercaseHost: true}\n", false},
	} {
		f := newEdgeFake()
		if out := applyEdge(t, f, tc.seed, edgeOptions(), false); !out.OK() {
			t.Fatalf("%s seed: %+v", name, out.Results)
		}
		want := ActionUpdate
		if tc.weak {
			want = ActionError
		}
		if c := planEdge(t, f, tc.next, edgeOptions(), false); c.Action != want {
			t.Errorf("%s = %+v, want %s", name, c, want)
		}
		if c := planEdge(t, f, tc.next, edgeOptions(), true); isDomainWeaken(c) != tc.weak {
			t.Errorf("%s with approval = %+v", name, c)
		}
	}
}
