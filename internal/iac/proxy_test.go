package iac

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// proxyDoer serves one managed proxy and records writes.
type proxyDoer struct {
	live   string
	writes []string
	body   map[string]string
}

func (d *proxyDoer) Do(_ context.Context, method, path string, body, out any) error {
	switch {
	case method == http.MethodGet && path == "/api/v1/system/proxy-integration":
		return json.Unmarshal([]byte(d.live), out)
	case method == http.MethodGet && path == "/api/v1/projects", method == http.MethodGet && path == "/api/v1/tags", method == http.MethodGet && path == "/api/v1/databases":
		return json.Unmarshal([]byte("[]"), out)
	case method == http.MethodGet && strings.HasPrefix(path, "/api/v1/nodes"):
		return json.Unmarshal([]byte("[]"), out)
	}
	d.writes = append(d.writes, method+" "+path)
	if b, ok := body.(map[string]string); ok {
		d.body = b
	}
	return nil
}

const proxyLive = `{"settings":{"integration":"traefik_file","dynamic_dir":"/etc/traefik/dyn","entrypoint_http":"web","entrypoint_https":"websecure","upstream_host":"host.docker.internal"},"domains":[{"file":"app.yml","state":"written"}]}`

func TestProxyIntegrationPlanUpdateDriftAndApply(t *testing.T) {
	opts := Options{Source: "git"}
	src := "version: 1\nkind: ProxyIntegration\nmetadata: {name: default}\nspec: {provider: traefik, entrypoint_https: edge}\n"
	d := &proxyDoer{live: proxyLive}
	res := mustBuild(t, src, opts)
	st, err := Load(context.Background(), d, res, opts)
	if err != nil {
		t.Fatal(err)
	}
	p := PlanFor(st, res, opts)
	if p.Summary.Update != 1 || len(p.Changes[0].Fields) != 1 || p.Changes[0].Fields[0].Path != "entrypoint_https" {
		t.Fatalf("plan = %+v", p.Changes)
	}
	if _, err := Apply(context.Background(), d, res, opts, ""); err != nil {
		t.Fatal(err)
	}
	if len(d.writes) != 1 || d.writes[0] != "PUT /api/v1/settings/proxy-integration" || d.body["entrypoint_https"] != "edge" || d.body["dynamic_dir"] != "/etc/traefik/dyn" {
		t.Fatalf("writes = %v body = %v", d.writes, d.body)
	}

	// Equal settings with a stale file is one update through apply, naming the file only.
	drifted := &proxyDoer{live: strings.Replace(strings.Replace(proxyLive, `"written"`, `"stale"`, 1), "websecure", "edge", 1)}
	st, err = Load(context.Background(), drifted, res, opts)
	if err != nil {
		t.Fatal(err)
	}
	p = PlanFor(st, res, opts)
	if p.Summary.Update != 1 || !strings.Contains(p.Changes[0].Fields[0].Old, "app.yml") {
		t.Fatalf("drift plan = %+v", p.Changes)
	}
}

func TestProxyIntegrationRejectsBadDocuments(t *testing.T) {
	for _, src := range []string{
		"version: 1\nkind: ProxyIntegration\nmetadata: {name: other}\nspec: {provider: nginx}\n",
		"version: 1\nkind: ProxyIntegration\nmetadata: {name: default}\nspec: {provider: apache}\n",
		"version: 1\nkind: ProxyIntegration\nmetadata: {name: default}\nspec: {provider: nginx, dynamic_dir: rel}\n",
	} {
		docs, issues := ParseDocuments([]Source{{Name: "t.yaml", Data: []byte(src)}})
		if len(issues) == 0 {
			_, issues = Build(docs, Options{})
		}
		if len(issues) == 0 {
			t.Errorf("accepted %q", src)
		}
	}
}
