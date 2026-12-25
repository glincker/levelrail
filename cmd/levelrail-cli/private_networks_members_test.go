package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

type pnmFakeService struct {
	Name    string `json:"name"`
	AppID   string `json:"app_id"`
	app     string
	project string
}

type pnmFake struct {
	net       apiclient.PrivateNetworkResource
	services  []pnmFakeService
	edges     []apiclient.PrivateNetworkMapEdge
	protected string
	putCode   int
	lands     bool
	inactive  bool
	// intruder joins the network on the second list read, after the plan.
	intruder string
	lists    int
	puts     []apiclient.PrivateNetworkRequest
}

func (f *pnmFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/api/v1/private-networks" && r.Method == http.MethodGet:
		f.lists++
		if f.lists == 2 && f.intruder != "" {
			f.net.Members = append(f.net.Members, f.intruder)
		}
		_ = json.NewEncoder(w).Encode(apiclient.PrivateNetworkList{Networks: []apiclient.PrivateNetworkResource{f.net}})
	case r.URL.Path == "/api/v1/private-networks/map":
		var apps []apiclient.PrivateNetworkMapApp
		for _, sv := range f.services {
			if !slices.ContainsFunc(apps, func(a apiclient.PrivateNetworkMapApp) bool { return a.ID == sv.AppID }) {
				apps = append(apps, apiclient.PrivateNetworkMapApp{ID: sv.AppID, Name: sv.app, ProjectID: sv.project})
			}
		}
		_ = json.NewEncoder(w).Encode(apiclient.PrivateNetworkMap{Apps: apps, Edges: f.edges})
	case r.URL.Path == "/api/v1/apps":
		_ = json.NewEncoder(w).Encode(f.services)
	case strings.HasSuffix(r.URL.Path, "/protection"):
		_ = json.NewEncoder(w).Encode(apiclient.AppProtection{Protected: strings.Contains(r.URL.Path, "/"+f.protected+"/")})
	case r.Method == http.MethodPut:
		var req apiclient.PrivateNetworkRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.puts = append(f.puts, req)
		if f.putCode == 0 || f.lands {
			f.net.Members = req.Members
		}
		if f.putCode != 0 {
			w.WriteHeader(f.putCode)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "unknown app in members"})
			return
		}
		_ = json.NewEncoder(w).Encode(apiclient.PrivateNetworkChange{ID: f.net.ID, Enforced: !f.inactive})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func newPNMFake(deny bool, members ...string) *pnmFake {
	f := &pnmFake{net: apiclient.PrivateNetworkResource{ID: "n1", Name: "backend", DefaultDeny: deny, Members: members}}
	for _, name := range []string{"api", "web", "cron", "worker", "api-pr-3"} {
		sv := pnmFakeService{Name: name, AppID: "id-" + name, app: name}
		if name == "web" || name == "worker" || name == "api-pr-3" {
			sv.project = "p1"
		}
		f.services = append(f.services, sv)
	}
	for _, name := range []string{"kafka-1", "kafka-2"} {
		f.services = append(f.services, pnmFakeService{Name: name, AppID: "id-kafka", app: "kafka"})
	}
	return f
}

func TestPrivateNetworksAddRemove(t *testing.T) {
	cases := []struct {
		name     string
		fake     func() *pnmFake
		args     []string
		code     int
		statuses map[string]string
		members  []string
		puts     int
		want     []string
	}{
		{name: "add one", fake: func() *pnmFake { return newPNMFake(false, "api") }, args: []string{"add", "backend", "cron", "--yes"},
			statuses: map[string]string{"cron": pnmAdded}, members: []string{"api", "cron"}, puts: 1, want: []string{`"newly_reaches"`}},
		{name: "add project with a member and a preview", fake: func() *pnmFake { return newPNMFake(false, "api", "web") },
			args:     []string{"add", "backend", "--project", "p1", "--yes"},
			statuses: map[string]string{"web": pnmNothing, "worker": pnmAdded, "api-pr-3": pnmPreview}, members: []string{"api", "web", "worker"}, puts: 1},
		{name: "default deny kept", fake: func() *pnmFake { return newPNMFake(true, "api") }, args: []string{"add", "backend", "cron", "--yes"},
			statuses: map[string]string{"cron": pnmAdded}, members: []string{"api", "cron"}, puts: 1, want: []string{"private-networks allow api cron"}},
		{name: "remove names the observed path", fake: func() *pnmFake {
			f := newPNMFake(false, "api", "web")
			f.edges = []apiclient.PrivateNetworkMapEdge{{A: "id-api", B: "id-web", Allowed: true, Observed: "connected"}}
			return f
		}, args: []string{"remove", "backend", "web", "--yes"}, statuses: map[string]string{"web": pnmRemoved}, members: []string{"api"}, puts: 1,
			want: []string{`"observed": "connected"`}},
		{name: "protected app left alone", fake: func() *pnmFake {
			f := newPNMFake(false, "api")
			f.protected = "cron"
			return f
		}, args: []string{"add", "backend", "cron", "--yes"}, code: exitAPIError, statuses: map[string]string{"cron": pnmProtected}, members: []string{"api"}},
		{name: "refused for another member", fake: func() *pnmFake {
			f := newPNMFake(false, "api")
			f.putCode = http.StatusBadRequest
			return f
		}, args: []string{"add", "backend", "cron", "--yes"}, code: exitAPIError, statuses: map[string]string{"cron": pnmRefused}, members: []string{"api"}, puts: 1,
			want: []string{"every member"}},
		{name: "stops on 429", fake: func() *pnmFake {
			f := newPNMFake(false, "api")
			f.putCode = http.StatusTooManyRequests
			return f
		}, args: []string{"add", "backend", "cron", "web", "--yes"}, code: exitAPIError,
			statuses: map[string]string{"cron": pnmRefused, "web": pnmNotTried}, members: []string{"api"}, puts: 1},
		{name: "stack app", fake: func() *pnmFake { return newPNMFake(false, "api") }, args: []string{"add", "backend", "kafka", "--yes"},
			statuses: map[string]string{"kafka": pnmAdded}, members: []string{"api", "kafka"}, puts: 1},
		{name: "one protected service protects the stack", fake: func() *pnmFake {
			f := newPNMFake(false, "api")
			f.protected = "kafka-2"
			return f
		}, args: []string{"add", "backend", "kafka", "--yes"}, code: exitAPIError, statuses: map[string]string{"kafka": pnmProtected}, members: []string{"api"}},
		{name: "a stack service is not an app", fake: func() *pnmFake { return newPNMFake(false, "api") }, args: []string{"add", "backend", "kafka-1", "--yes"},
			code: exitAPIError, statuses: map[string]string{"kafka-1": pnmRefused}, members: []string{"api"}, want: []string{"name the app"}},
		{name: "leaving default deny unhides the name", fake: func() *pnmFake { return newPNMFake(true, "api", "cron") }, args: []string{"remove", "backend", "cron", "--yes"},
			statuses: map[string]string{"cron": pnmRemoved}, members: []string{"api"}, puts: 1, want: []string{pnmMeshResolves}},
		{name: "5xx that landed is not sent again", fake: func() *pnmFake {
			f := newPNMFake(false, "api")
			f.putCode, f.lands = http.StatusBadGateway, true
			return f
		}, args: []string{"add", "backend", "cron", "--yes"}, code: exitAPIError, statuses: map[string]string{"cron": pnmAdded}, members: []string{"api", "cron"}, puts: 1,
			want: []string{"whether it is enforced is unknown"}},
		{name: "changed since the plan", fake: func() *pnmFake {
			f := newPNMFake(false, "api")
			f.intruder = "worker"
			return f
		}, args: []string{"add", "backend", "cron", "--yes"}, code: exitAPIError, statuses: map[string]string{"cron": pnmChanged}, members: []string{"api", "worker"}},
		{name: "not enforced", fake: func() *pnmFake {
			f := newPNMFake(false, "api")
			f.inactive = true
			return f
		}, args: []string{"add", "backend", "cron", "--yes"}, code: exitAPIError, statuses: map[string]string{"cron": pnmAdded}, members: []string{"api", "cron"}, puts: 1,
			want: []string{`"enforced": false`}},
		{name: "dry run", fake: func() *pnmFake { return newPNMFake(false, "api") }, args: []string{"add", "backend", "cron", "--dry-run"},
			statuses: map[string]string{"cron": pnmToAdd}, members: []string{"api"}},
		{name: "unknown network", fake: func() *pnmFake { return newPNMFake(false, "api") }, args: []string{"add", "nope", "cron", "--yes"},
			code: exitValidation, members: []string{"api"}},
		{name: "no terminal without yes", fake: func() *pnmFake { return newPNMFake(false, "api") }, args: []string{"add", "backend", "cron"},
			code: exitValidation, members: []string{"api"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := tc.fake()
			srv := httptest.NewServer(f)
			t.Cleanup(srv.Close)
			var out, errOut bytes.Buffer
			args := append([]string{"private-networks"}, tc.args...)
			args = append(args, "--json", "--api-url", srv.URL, "--token", "test-token")
			code := run("levelrail-cli", args, &out, &errOut, func(string) (string, bool) { return "", false })
			if code != tc.code {
				t.Fatalf("exit %d, want %d\n%s%s", code, tc.code, out.String(), errOut.String())
			}
			var res pnmResult
			if err := json.Unmarshal(out.Bytes(), &res); err != nil {
				t.Fatalf("stdout is not one JSON document: %v\n%s", err, out.String())
			}
			for _, a := range res.Apps {
				if a.Status != tc.statuses[a.App] {
					t.Errorf("%s: status %q, want %q", a.App, a.Status, tc.statuses[a.App])
				}
			}
			if len(res.Apps) != len(tc.statuses) {
				t.Errorf("apps = %+v, want %v", res.Apps, tc.statuses)
			}
			slices.Sort(f.net.Members)
			if !slices.Equal(f.net.Members, tc.members) {
				t.Errorf("members = %v, want %v", f.net.Members, tc.members)
			}
			if len(f.puts) != tc.puts {
				t.Errorf("writes = %d, want %d", len(f.puts), tc.puts)
			}
			for _, p := range f.puts {
				if p.DefaultDeny != f.net.DefaultDeny {
					t.Errorf("default_deny changed: %+v", p)
				}
			}
			for _, s := range tc.want {
				if !strings.Contains(out.String(), s) {
					t.Errorf("output lacks %q:\n%s", s, out.String())
				}
			}
		})
	}
}
