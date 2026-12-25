package appaddr

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/privnet"
	"github.com/glincker/levelrail/internal/store"
)

func single(name string, port int, env map[string]string) store.DesiredService {
	return store.DesiredService{Name: name, AppID: name, ProjectID: "p", Port: port, Env: env}
}

func world(services ...store.DesiredService) World {
	w := World{Services: services, LocalNodeID: ""}
	seen := map[string]bool{}
	for _, s := range services {
		if !seen[s.AppID] {
			seen[s.AppID] = true
			w.Apps = append(w.Apps, store.App{ID: s.AppID, Name: s.AppID, ProjectID: s.ProjectID})
		}
	}
	return w
}

func TestAnalyzeValues(t *testing.T) {
	api := single("api", 8080, nil)
	api.Domains = []string{"api.example.com"}
	for _, tc := range []struct {
		name, key, value, kind, newValue string
		rule                             bool
	}{
		{name: "wrong port and not connected", key: "API_URL", value: "http://u:pw@api:3000/v1?x=1", kind: ProblemWrongPort, newValue: "http://u:pw@api:3000/v1?x=1", rule: true}, //nolint:gosec // G101: made-up URLs the analyzer is tested with
		{name: "not connected", key: "API_URL", value: "http://api:8080", kind: ProblemNotConnected, newValue: "http://api:8080", rule: true},
		{name: "loopback", key: "API_URL", value: "http://localhost:8080/x", kind: ProblemLoopback, newValue: "http://api:8080/x", rule: true},
		{name: "host port pair", key: "API_ADDR", value: "api:3000", kind: ProblemWrongPort, newValue: "api:3000", rule: true},
		{name: "browser prefix", key: "NEXT_PUBLIC_API_URL", value: "http://api:8080/x", kind: ProblemBrowser, newValue: "https://api.example.com/x"},
		{name: "browser public address is right", key: "VITE_API_URL", value: "https://api.example.com"},
		{name: "unknown name", key: "API_URL", value: "http://nope:1234", kind: ProblemUnknownName, newValue: "http://nope:1234"},
		{name: "public domain next door", key: "API_URL", value: "https://api.example.com", kind: ProblemPublicDomain, newValue: "https://api.example.com"},
		{name: "listen host", key: "HOST", value: "localhost"},
		{name: "bind address", key: "LISTEN_ADDR", value: "127.0.0.1:9999"},
		{name: "cors origin", key: "CORS_ORIGIN", value: "http://localhost:5000"},
		{name: "own port", key: "SELF_URL", value: "http://localhost:3000"},
		{name: "outside host", key: "API_URL", value: "https://api.stripe.com/v1"},
		{name: "database url", key: "DATABASE_URL", value: "postgres://u:p@db:5432/x"}, //nolint:gosec // G101: made-up URLs the analyzer is tested with
		{name: "unescaped password", key: "API_URL", value: "http://u:12#34@api:3000"},
		{name: "password cut at a semicolon", key: "API_URL", value: "http://admin:12345;x@host"},
		{name: "password cut after an at sign", key: "API_URL", value: "http://u:p@12345;x@host"},
		{name: "user and password in a list", key: "API_HOSTS", value: "admin:12345,x@host"},
		{name: "second url has a password", key: "API_URLS", value: "http://api:8080,http://u:pw@db.example.com", kind: ProblemNotConnected, newValue: "http://api:8080,http://u:pw@db.example.com", rule: true}, //nolint:gosec // G101: made-up URLs the analyzer is tested with
		{name: "not an address", key: "IMAGE", value: "redis:7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Analyze(world(single("web", 3000, map[string]string{tc.key: tc.value}), api))
			if tc.kind == "" {
				if len(got) != 0 {
					t.Fatalf("findings = %+v, want none", got)
				}
				return
			}
			if len(got) != 1 || got[0].Kind != tc.kind || got[0].NeedsRule != tc.rule {
				t.Fatalf("findings = %+v, want kind %s rule %v", got, tc.kind, tc.rule)
			}
			out, ok := Rewrite(tc.value, got)
			if !ok || out != tc.newValue {
				t.Fatalf("rewrite = %q (%v), want %q", out, ok, tc.newValue)
			}
			if said := got[0].Explain(); strings.Contains(said, "pw") || strings.Contains(said, "/v1") {
				t.Fatalf("explanation leaks the value: %s", said)
			}
		})
	}
}

func TestAnalyzePortsNeedACheck(t *testing.T) {
	analyzeOne := func(value string, caps []string) Finding {
		t.Helper()
		api := single("api", 8080, nil)
		api.GrantedCaps = caps
		w := world(single("web", 3000, map[string]string{"API_URL": value}), api)
		w.Rules = []privnet.Rule{{ID: "r", From: "web", To: "api"}}
		got := Analyze(w)
		if len(got) != 1 {
			t.Fatalf("%s: findings = %+v", value, got)
		}
		return got[0]
	}
	if f := analyzeOne("http://api:3000", nil); !f.NeedsCheck || f.NewPort != 8080 || f.LeavesPort() {
		t.Fatalf("connected wrong port: %+v", f)
	}
	if f := analyzeOne("http://localhost:8080", nil); !f.NeedsCheck || f.NewHost != "api" {
		t.Fatalf("loopback: %+v", f)
	}
	for _, value := range []string{"http://api:3000", "http://localhost:8080"} {
		if f := analyzeOne(value, []string{dockerguard.HostNetworkGrantCap}); f.Fixable() || f.NoFix != NoFixHostNetwork {
			t.Fatalf("%s with host networking: %+v", value, f)
		}
	}
	got := Analyze(world(single("web", 3000, map[string]string{"API_URL": "http://api:3000"}), single("api", 8080, nil)))
	if len(got) != 1 || got[0].NeedsCheck || got[0].ChangesValue() || !got[0].NeedsRule || !got[0].LeavesPort() {
		t.Fatalf("wrong port without a rule: %+v", got)
	}
}

func TestAnalyzeStackMembersAndServers(t *testing.T) {
	front := store.DesiredService{Name: "shop-web", AppID: "shop", ProjectID: "p", Port: 3000, Env: map[string]string{"API_URL": "http://shop-api:8080"}}
	back := store.DesiredService{Name: "shop-api", AppID: "shop", ProjectID: "p", Port: 8080}
	got := Analyze(world(front, back))
	if len(got) != 1 || got[0].Kind != ProblemUnknownName || got[0].NewHost != "api" || got[0].NeedsRule {
		t.Fatalf("stack member: %+v", got)
	}

	web, api := single("web", 3000, map[string]string{"API_URL": "http://api:8080"}), single("api", 8080, nil)
	api.NodeID = "other"
	got = Analyze(world(web, api))
	if len(got) != 1 || got[0].NoFix != NoFixMeshOff || got[0].Fixable() {
		t.Fatalf("two servers, mesh off: %+v", got)
	}
	w := world(web, api)
	w.MeshZone = "mesh.internal"
	port := 18080
	w.Services[1].HostPort, w.Services[1].BindAddress = &port, "public"
	got = Analyze(w)
	if len(got) != 1 || got[0].NewHost != "api.mesh.internal" || got[0].NewPort != port {
		t.Fatalf("two servers, mesh on: %+v", got)
	}
}
