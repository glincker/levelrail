package api

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/lanname"
	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/store"
)

func stubLANNetwork(t *testing.T) {
	t.Helper()
	prevNets, prevListen := hostInterfaceNets, lanNamesListen
	t.Cleanup(func() { hostInterfaceNets, lanNamesListen = prevNets, prevListen })
	hostInterfaceNets = func() map[string][]*net.IPNet {
		ipnet := func(ip string) []*net.IPNet {
			return []*net.IPNet{{IP: net.ParseIP(ip), Mask: net.CIDRMask(24, 32)}}
		}
		return map[string][]*net.IPNet{"eth0": ipnet("192.168.1.20"), "eth1": ipnet("203.0.113.5"), "docker0": ipnet("172.17.0.1")}
	}
	lanNamesListen = func(lanname.Link) (net.PacketConn, error) { return nil, errors.New("port is busy") }
}

func TestLANNamesRequests(t *testing.T) {
	stubLANNetwork(t)
	f := previewDomainSetupFixture(t)
	f.rt.fixit.store = f.db
	seedAppWithDomains(t, f.db)
	call := func(method, path, body string, want int) lanNamesResponse {
		t.Helper()
		rec := f.do(t, method, lanNamesPath+path, body)
		var out lanNamesResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body.String())
		}
		return out
	}

	st := call("GET", "", "", http.StatusOK)
	if st.Enabled || st.Names == nil || len(st.Networks) != 1 || st.Networks[0].Address != "192.168.1.20" || len(st.Candidates) != 1 || st.Candidates[0].Name != "web.local" {
		t.Fatalf("status: %+v", st)
	}
	call("PATCH", "", `{}`, http.StatusBadRequest)
	call("PATCH", "", `{"enabled":true}`, http.StatusOK)
	if !f.rt.LANNamesNeeded(t.Context()) {
		t.Error("not enabled")
	}

	f.patchDomains(t, `{"add":["web.local"],"dns":"off"}`)
	st = call("GET", "", "", http.StatusOK)
	if len(st.Candidates) != 0 || len(st.Names) != 1 || st.Names[0].State != lanname.StatePending || !strings.HasPrefix(st.Names[0].URL, "https://web.local") {
		t.Fatalf("a typed name must wait: %+v", st)
	}
	call("POST", "/approve", `{"names":[]}`, http.StatusBadRequest)
	call("POST", "/approve", `{"names":[{"name":"web.local","app":"other"}]}`, http.StatusConflict)
	st = call("POST", "/approve", `{"names":[{"name":"web.local","app":"web"}]}`, http.StatusOK)
	if st.Names[0].State != lanname.StateChecking || !strings.Contains(st.Networks[0].Error, "port is busy") {
		t.Errorf("approved: %+v", st)
	}
	if e := lanDNSAudit(t, f, auditLANNamesApprove); e.StatusCode != 200 || !strings.Contains(e.Detail, "web.local=web") {
		t.Errorf("audit: %+v", e)
	}
}

func TestLANNamesForNewApps(t *testing.T) {
	stubLANNetwork(t)
	f := previewDomainSetupFixture(t)
	f.rt.fixit.store = f.db
	attach := func() string {
		return f.rt.attachAppsBaseDomain(t.Context(), &appResource{Name: "fresh"})
	}
	if got := attach(); got != "" {
		t.Fatalf("while off: %q", got)
	}
	if rec := f.do(t, "PATCH", lanNamesPath, `{"enabled":true,"new_apps":true}`); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if got := attach(); got != "fresh.local" {
		t.Errorf("new app: %q", got)
	}
	if d := f.rt.dnsForAutoDomain(t.Context(), authedRequest(t, f.cookie, "POST", "/api/v1/apps", ""), "photos", "photos.local"); d.DNS != dnsResultSkipped {
		t.Errorf("no DNS record is needed: %+v", d)
	}
	for _, app := range []string{"photos", "nas"} {
		if rec := f.do(t, "POST", "/api/v1/apps", `{"name":"`+app+`","image":"levelrail/web:1","port":3000}`); rec.Code != http.StatusCreated {
			t.Fatalf("create %s: %d %s", app, rec.Code, rec.Body.String())
		}
	}
	seedAppWithDomains(t, f.db, "web.local")
	st, err := f.rt.lanNamesManager().Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range st.Names {
		if waits := n.State == lanname.StatePending; waits != (n.Name != "photos.local") {
			t.Errorf("only the name the server gave a new app may skip approval: %+v", n)
		}
	}
	if len(st.Names) != 3 {
		t.Errorf("names: %+v", st.Names)
	}
	s, err := f.db.GetIngressSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.AppsBaseDomain = "apps.example.com"
	if err := f.db.UpdateIngressSettings(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	if got := attach(); got != "fresh.apps.example.com" {
		t.Errorf("a base domain wins: %q", got)
	}
}

func TestLANNamesKeepAccessRules(t *testing.T) {
	const public = "app.example.com"
	for name, protect := range map[string]func(*store.DB) error{
		"sign-in": func(db *store.DB) error {
			return db.SetDomainAuthGate(t.Context(), store.DomainAuthGate{Domain: public, Enabled: true, Provider: store.GateProviderBuiltin, CheckPath: "/"})
		},
		"password": func(db *store.DB) error { return db.SetDomainBasicAuth(t.Context(), public, "ops") },
		"policy":   func(db *store.DB) error { return db.SetDomainTrafficPolicy(t.Context(), public, "geo", []byte(`{}`)) },
		"api key": func(db *store.DB) error {
			return db.SetDomainKeyGate(t.Context(), store.DomainKeyGate{Domain: public, Enabled: true, HeaderName: "X-API-Key"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			stubLANNetwork(t)
			f := previewDomainSetupFixture(t)
			f.rt.fixit.store = f.db
			seedAppWithDomains(t, f.db, public)
			if err := protect(f.db); err != nil {
				t.Fatal(err)
			}
			var st lanNamesResponse
			if err := json.Unmarshal(f.do(t, "GET", lanNamesPath, "").Body.Bytes(), &st); err != nil {
				t.Fatal(err)
			}
			if len(st.Candidates) != 0 || len(st.Guarded) != 1 || st.Guarded[0].App != "web" {
				t.Errorf("status: %+v", st)
			}
			for _, call := range [][3]string{
				{"PATCH", "/api/v1/apps/web/domains", `{"add":["web.local"],"dns":"off"}`},
				{"PATCH", "/api/v1/apps/web/domains", `{"set":["web.local"],"dns":"off"}`},
				{"PUT", "/api/v1/apps/web", `{"name":"web","image":"levelrail/web:1","port":3000,"domains":["app.example.com","web.local"]}`},
				{"POST", "/api/v1/apps/web/domains/web.local/go-live", f.runBody(t, "web.local")},
			} {
				if rec := f.do(t, call[0], call[1], call[2]); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "web.local") {
					t.Errorf("%s %s: %d %s", call[0], call[1], rec.Code, rec.Body.String())
				}
			}
			// A name from before the rule may stay on the app but is not approved.
			seedAppWithDomains(t, f.db, public, "web.local")
			f.patchDomains(t, `{"set":["app.example.com","web.local"],"dns":"off"}`)
			if rec := f.do(t, "POST", lanNamesPath+"/approve", `{"names":[{"name":"web.local","app":"web"}]}`); rec.Code != http.StatusConflict {
				t.Errorf("approve: %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestLANNamesRefusedWhenRulesCannotBeRead(t *testing.T) {
	f := previewDomainSetupFixture(t)
	seedAppWithDomains(t, f.db, "app.example.com")
	if _, err := f.db.ExecContext(t.Context(), `DROP TABLE domain_basic_auth`); err != nil {
		t.Fatal(err)
	}
	if rec := f.do(t, "PATCH", "/api/v1/apps/web/domains", `{"add":["web.local"],"dns":"off"}`); rec.Code != http.StatusInternalServerError {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestLANNamesGuardOnCloneComposeAndImport(t *testing.T) {
	const public = "app.example.com"
	setup := func(t *testing.T) *goLiveFixture {
		t.Helper()
		stubLANNetwork(t)
		return previewDomainSetupFixture(t)
	}
	protect := func(t *testing.T, f *goLiveFixture) {
		t.Helper()
		if err := f.db.SetDomainBasicAuth(t.Context(), public, "ops"); err != nil {
			t.Fatal(err)
		}
	}
	refused := func(t *testing.T, code int, body, name string) {
		t.Helper()
		if code != http.StatusConflict || !strings.Contains(body, name) || !strings.Contains(body, "without them") {
			t.Errorf("%d %s", code, body)
		}
	}
	t.Run("clone", func(t *testing.T) {
		f := setup(t)
		seedAppWithDomains(t, f.db, public, "web.local")
		protect(t, f)
		rec := f.do(t, "POST", "/api/v1/apps/web/clone", `{"new_name":"web-copy","domains":"suffix","domain_suffix":"copy"}`)
		refused(t, rec.Code, rec.Body.String(), "web-copy.local")
		if _, err := f.db.GetDesiredService(t.Context(), "web-copy"); !errors.Is(err, store.ErrServiceNotFound) {
			t.Errorf("clone saved: %v", err)
		}
	})
	t.Run("compose", func(t *testing.T) {
		f := setup(t)
		body := func(domain string) string {
			return "services:\n  web:\n    image: nginx:1.27\n    ports: [\"80\"]\nx-levelrail-domains:\n  web: " + domain + "\n"
		}
		if rec := f.do(t, "POST", "/api/v1/apps/shop/compose", body(public)); rec.Code >= http.StatusMultipleChoices {
			t.Fatalf("first deploy: %d %s", rec.Code, rec.Body.String())
		}
		protect(t, f)
		rec := f.do(t, "POST", "/api/v1/apps/shop/compose", body("web.local"))
		refused(t, rec.Code, rec.Body.String(), "web.local")
	})
	t.Run("platform import", func(t *testing.T) {
		f := setup(t)
		if err := f.db.CreateStandaloneDomain(t.Context(), store.StandaloneDomain{Domain: public, Target: "127.0.0.1:3000", TargetKind: "port"}); err != nil {
			t.Fatal(err)
		}
		protect(t, f)
		_, err := (&importApplier{rt: f.rt}).CreateApp(t.Context(), platformimport.AppPlan{Name: "web", Image: "nginx:1.27", Port: 80, Replicas: 1, Domains: []string{public, "web.local"}})
		if err == nil || !strings.Contains(err.Error(), "web.local would open it without them") {
			t.Errorf("err: %v", err)
		}
		if _, err := f.db.GetDesiredService(t.Context(), "web"); !errors.Is(err, store.ErrServiceNotFound) {
			t.Errorf("app saved: %v", err)
		}
	})
}
