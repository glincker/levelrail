package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Every catalog template goes through the real install or compose deploy route,
// then the stored desired state is checked for what the container engine would choke on.
func TestCatalogTemplates_DeployThroughEngine(t *testing.T) {
	// The preflight reads the real host kernel; this test checks deploy output, not the runner.
	prev := kernelModuleLoaded
	kernelModuleLoaded = func(string) (bool, bool) { return true, true }
	t.Cleanup(func() { kernelModuleLoaded = prev })
	var tested int
	for _, tpl := range catalog.Templates() {
		variants := []bool{false}
		if tpl.Manifest != nil && len(tpl.Manifest.Domains) > 0 {
			variants = append(variants, true)
		}
		tested++
		for _, withDomains := range variants {
			name := tpl.ID
			if withDomains {
				name += "/domains"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				checkTemplateDeploys(t, tpl, withDomains)
			})
		}
	}
	t.Logf("templates tested: %d", tested)
}

func checkTemplateDeploys(t *testing.T, tpl catalog.Template, withDomains bool) {
	rt, db := newTestRouterWithComposeSecrets(t)
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	// Elevated tiers are off by default; the operator turning them on is part of installing these.
	for _, def := range runtimesettings.Definitions() {
		if strings.HasPrefix(def.Key, "templates.cap") && def.Kind == runtimesettings.KindBool {
			if _, err := rt.runtimeSettings.Set(context.Background(), def.Key, json.RawMessage(`true`), "test"); err != nil {
				t.Fatalf("enable %s: %v", def.Key, err)
			}
		}
	}
	cookie := loginTestSession(t, rt, db)
	do := func(path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, path, body))
		return rec
	}

	var rec *httptest.ResponseRecorder
	if m := tpl.Manifest; m != nil {
		env := map[string]string{}
		for _, p := range m.Env {
			if p.Required && p.Default == "" && p.Generate == "" && p.Type == "" {
				env[p.Key] = dummyPromptValue(p.Key)
			}
		}
		domains := map[string]string{}
		if withDomains {
			for _, d := range m.Domains {
				domains[d.Service] = d.Service + ".example.com"
			}
		}
		body, _ := json.Marshal(map[string]any{"name": "t", "env": env, "domains": domains, "allow_platform_mismatch": true})
		rec = do("/api/v1/service-templates/"+tpl.ID+"/install", string(body))
	} else {
		// The wizard path: the operator fills what cannot be generated, then deploys the compose body.
		body := tpl.Compose
		for _, token := range unresolvedTokens(t, body) {
			body = strings.ReplaceAll(body, token, "dummyvalue")
		}
		rec = do("/api/v1/apps/t/compose", body)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("deploy refused: %d %s", rec.Code, strings.TrimSpace(rec.Body.String()))
	}

	services, err := db.ListServicesByApp(context.Background(), "t")
	if err != nil || len(services) == 0 {
		t.Fatalf("no stored services: %v", err)
	}
	escaped := strings.Contains(tpl.Compose, "$$")
	for _, s := range services {
		if strings.Contains(s.Image, "$") {
			t.Errorf("%s: image %q is not expanded", s.Name, s.Image)
		}
		for k, v := range s.Env {
			if !escaped && strings.Contains(v, "${") {
				t.Errorf("%s: env %s=%q is not expanded", s.Name, k, v)
			}
		}
		argv := append(slices.Clone(s.Entrypoint), s.Command...)
		if !escaped && !slices.Contains(argv, "-c") && !slices.Contains(argv, "-ec") {
			for _, a := range argv {
				if strings.Contains(a, "${") {
					t.Errorf("%s: command %q is not expanded and no shell runs it", s.Name, a)
				}
			}
		}
		if s.Health != nil && s.Health.Readiness != nil {
			if err := s.Health.Readiness.ProbeConfig().Validate(); err != nil {
				t.Errorf("%s: readiness probe: %v", s.Name, err)
			}
		}
	}

	f, err := compose.Parse([]byte(tpl.Compose))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	users := map[string][]string{}
	for key, svc := range f.Services {
		for _, v := range svc.Volumes {
			if v.HostPath == "" && v.Name != "" && !f.SharedVolumes[v.Name] && !slices.Contains(users[v.Name], key) {
				users[v.Name] = append(users[v.Name], key)
			}
		}
	}
	for vol, keys := range users {
		if len(keys) > 1 {
			sort.Strings(keys)
			t.Errorf("volume %q is used by %v but is not marked x-levelrail-shared, so each gets its own copy", vol, keys)
		}
	}
}

func dummyPromptValue(key string) string {
	switch {
	case strings.Contains(key, "EMAIL"):
		return "admin@example.com"
	case strings.Contains(key, "URL"):
		return "https://app.example.com"
	case strings.Contains(key, "DOMAIN"), strings.Contains(key, "HOST"):
		return "app.example.com"
	}
	return "dummyvalue0123456789dummyvalue0123456789"
}

func unresolvedTokens(t *testing.T, body string) []string {
	t.Helper()
	f, err := compose.Parse([]byte(body))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	_, unresolved, err := compose.ResolveMagicVars(f,
		func(_, _ string, _ int) (string, error) { return "x", nil },
		func(_, _, _ string) error { return nil })
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	var out []string
	for _, u := range unresolved {
		out = append(out, u.Token)
	}
	return out
}
