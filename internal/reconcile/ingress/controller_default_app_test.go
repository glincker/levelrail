package ingress

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

func defaultAppOption(name string, forgot *[]string) Option {
	return WithDefaultApp(DefaultApp{
		Name: func(context.Context) string { return name },
		Forget: func(_ context.Context, n string) {
			if forgot != nil {
				*forgot = append(*forgot, n)
			}
		},
	})
}

func reconcileDefaultApp(t *testing.T, st *fakeStore, rt *fakeRuntime, opts ...Option) (*ingress.Config, string) {
	t.Helper()
	applier := &fakeApplier{}
	base := []Option{WithLogger(slog.New(slog.DiscardHandler)), WithDashboardDial("127.0.0.1:8080"), WithPublicHost("203.0.113.7"),
		WithCertStore(ipTestStore(t)), WithHTTPRedirect(true)}
	if _, err := New(st, rt, applier, append(base, opts...)...).Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	raw, err := json.Marshal(applier.lastCfg)
	if err != nil {
		t.Fatal(err)
	}
	return applier.lastCfg, string(raw)
}

func defaultAppFixture(t *testing.T) (*fakeStore, *fakeRuntime) {
	t.Helper()
	rt := newFakeRuntime()
	st := &fakeStore{settings: store.IngressSettings{PrimaryDomain: "dash.levelrail.dev"}}
	for _, name := range []string{"web", "other", "idle"} {
		svc := store.DesiredService{Name: name, Image: name + ":v1", Port: 80, Domains: []string{name + ".example.com"}}
		st.services = append(st.services, svc)
		if name != "idle" {
			rt.seedRunning(application.ContainerName(svc.Name, svc.Image, ""), 34567)
		}
	}
	return st, rt
}

// catchAll returns the routes of a server that match on "no known host".
func catchAll(cfg *ingress.Config, server string) (out []ingress.Route) {
	if s := cfg.Apps.HTTP.Servers[server]; s != nil {
		for _, r := range s.Routes {
			if len(r.Match) == 1 && len(r.Match[0].Not) > 0 {
				out = append(out, r)
			}
		}
	}
	return out
}

func TestReconcileDefaultAppOffLeavesConfigIdentical(t *testing.T) {
	st, rt := defaultAppFixture(t)
	_, want := reconcileDefaultApp(t, st, rt)
	_, got := reconcileDefaultApp(t, st, rt, defaultAppOption("", nil), ipMode("off"))
	if got != want {
		t.Fatalf("an unset default app changed the config:\n%s\n%s", got, want)
	}
	if strings.Contains(want, "203.0.113.7") || strings.Contains(want, "acme-challenge") {
		t.Errorf("config without a default app mentions it: %s", want)
	}
}

func TestReconcileDefaultAppRoutesUnmatchedAndExcludesKnownHosts(t *testing.T) {
	st, rt := defaultAppFixture(t)
	st.registry = store.RegistrySettings{Enabled: true, Host: "registry.example.com"}
	st.statusPage = store.StatusPageSettings{Enabled: false, CustomDomain: "status.example.com"}
	cfg, raw := reconcileDefaultApp(t, st, rt, defaultAppOption("web", nil), ipMode("off"))
	for _, server := range []string{defaultServerName, defaultServerName + "-http"} {
		routes := catchAll(cfg, server)
		if len(routes) != 1 {
			t.Fatalf("%s catch all routes = %d: %.2000s", server, len(routes), raw)
		}
		not := routes[0].Match[0].Not
		if len(not) != 2 || not[0].Path[0] != ingress.ACMEChallengePath {
			t.Fatalf("%s exclusions = %+v", server, not)
		}
		excluded := strings.Join(not[1].Host, " ")
		for _, h := range []string{"dash.levelrail.dev", "other.example.com", "idle.example.com", "registry.example.com", "status.example.com", "web.example.com"} {
			if !strings.Contains(excluded, h) {
				t.Errorf("%s does not exclude %s: %s", server, h, excluded)
			}
		}
		if strings.Contains(excluded, "203.0.113.7") {
			t.Errorf("%s excludes its own address", server)
		}
	}
	if strings.Contains(raw, defaultAppPlaceholder) || !strings.Contains(raw, `"default_sni":"203.0.113.7"`) {
		t.Errorf("config = %.2000s", raw)
	}
	state, ok := ingress.CurrentDefaultAppState()
	if !ok || !state.Routed || !state.HTTP || len(state.Addresses) != 1 {
		t.Errorf("state = %+v %v", state, ok)
	}
}

func TestReconcileDefaultAppWithoutAnyDomain(t *testing.T) {
	rt := newFakeRuntime()
	svc := store.DesiredService{Name: "solo", Image: "solo:v1", Port: 80}
	rt.seedRunning(application.ContainerName(svc.Name, svc.Image, ""), 34567)
	st := &fakeStore{services: []store.DesiredService{svc}, settings: store.IngressSettings{FallbackDomainsDisabled: true}}
	cfg, raw := reconcileDefaultApp(t, st, rt, defaultAppOption("solo", nil), ipMode("off"))
	if len(catchAll(cfg, defaultServerName)) != 1 || strings.Contains(raw, defaultAppPlaceholder) {
		t.Fatalf("config = %.2000s", raw)
	}
}

func TestReconcileDefaultAppAppliesBasicAuthAndKeepsItOffPlainHTTP(t *testing.T) {
	st, rt := defaultAppFixture(t)
	st.basicAuth = []store.DomainBasicAuth{{Domain: "web.example.com", Username: "u"}}
	cfg, raw := reconcileDefaultApp(t, st, rt, defaultAppOption("web", nil), ipMode("off"),
		WithDomainBasicAuthSecrets(&fakePasswordResolver{passwords: map[string]string{store.DomainBasicAuthSecretsKey("web.example.com"): "hunter2hunter2"}}))
	main := catchAll(cfg, defaultServerName)
	if len(main) != 1 {
		t.Fatalf("config = %.2000s", raw)
	}
	handle, err := json.Marshal(main[0].Handle)
	if err != nil || !strings.Contains(string(handle), "http_basic") {
		t.Fatalf("default route lacks basic auth: %s", handle)
	}
	if n := len(catchAll(cfg, defaultServerName+"-http")); n != 0 {
		t.Fatalf("a protected app is served on plain http: %.2000s", raw)
	}
}

func TestReconcileDefaultAppFailsClosed(t *testing.T) {
	tests := []struct {
		name, app, reason string
		prepare           func(*fakeStore)
		opts              []Option
	}{
		{name: "basic auth cannot be resolved", app: "web", reason: "not routed", prepare: func(s *fakeStore) {
			s.basicAuth = []store.DomainBasicAuth{{Domain: "web.example.com", Username: "u"}}
		}},
		{name: "no running backend", app: "idle", reason: "no running backend"},
		{name: "dashboard on the address", app: "web", reason: "ip_hosting", opts: []Option{ipMode("public")}},
		{name: "unknown app", app: "gone", reason: "no app named"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, rt := defaultAppFixture(t)
			if tt.prepare != nil {
				tt.prepare(st)
			}
			var forgot []string
			opts := append([]Option{defaultAppOption(tt.app, &forgot)}, tt.opts...)
			cfg, raw := reconcileDefaultApp(t, st, rt, opts...)
			if n := len(catchAll(cfg, defaultServerName)) + len(catchAll(cfg, defaultServerName+"-http")); n != 0 {
				t.Fatalf("default route present: %.2000s", raw)
			}
			state, _ := ingress.CurrentDefaultAppState()
			if state.Routed || !strings.Contains(state.Reason, tt.reason) {
				t.Errorf("state = %+v, want reason containing %q", state, tt.reason)
			}
			if (tt.app == "gone") != (len(forgot) == 1) {
				t.Errorf("forgot = %v", forgot)
			}
		})
	}
}

func TestReconcileDefaultAppWithoutAListenerIsNotRouted(t *testing.T) {
	rt := newFakeRuntime()
	svc := store.DesiredService{Name: "solo", Image: "solo:v1", Port: 80}
	rt.seedRunning(application.ContainerName(svc.Name, svc.Image, ""), 34567)
	st := &fakeStore{services: []store.DesiredService{svc}, settings: store.IngressSettings{FallbackDomainsDisabled: true}}
	cfg, raw := reconcileDefaultApp(t, st, rt, defaultAppOption("solo", nil), WithHTTPRedirect(false))
	if n := len(catchAll(cfg, defaultServerName)) + len(catchAll(cfg, defaultServerName+"-http")); n != 0 {
		t.Fatalf("catch all routes = %d: %.2000s", n, raw)
	}
	if state, _ := ingress.CurrentDefaultAppState(); state.Routed || !strings.Contains(state.Reason, "no listener") {
		t.Errorf("state = %+v", state)
	}
}
