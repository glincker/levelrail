package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/certflow"
	"github.com/glincker/levelrail/internal/store"
)

func factsOf(g topologyGraph, id string) *topologyFacts {
	for _, n := range g.Nodes {
		if n.ID == id {
			return n.Facts
		}
	}
	return nil
}

func TestTopologyAppDeployFacts(t *testing.T) {
	svcs := []store.DesiredService{
		{Name: "live", Image: "web:1", Replicas: 2},
		{Name: "fresh", Image: "web:1", Replicas: 1},
		{Name: "bare"},
	}
	g := buildTopologyGraph(svcs, nil, nil, nil)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	applyAppDeployFacts(&g, svcs, map[string]time.Time{"live": at})

	live := factsOf(g, "app:live")
	if live.Deployed == nil || !*live.Deployed || live.LastDeployAt == nil || !live.LastDeployAt.Equal(at) || *live.ReplicasDesired != 2 {
		t.Fatalf("live facts = %+v", live)
	}
	if fresh := factsOf(g, "app:fresh"); fresh.Deployed == nil || *fresh.Deployed || fresh.LastDeployAt != nil {
		t.Fatalf("fresh facts = %+v", fresh)
	}
	if bare := factsOf(g, "app:bare"); bare.Deployed == nil || *bare.Deployed || bare.ReplicasDesired != nil {
		t.Fatalf("bare facts = %+v", bare)
	}

	// Unknown deploy state (no source) must leave the deploy facts out.
	g2 := buildTopologyGraph(svcs, nil, nil, nil)
	applyAppDeployFacts(&g2, svcs, nil)
	if f := factsOf(g2, "app:live"); f.Deployed != nil || f.LastDeployAt != nil {
		t.Fatalf("no source facts = %+v", f)
	}
	if f := factsOf(g2, "app:bare"); f != nil {
		t.Fatalf("bare with no data should have no facts, got %+v", f)
	}
}

func TestTopologyCertSharedAndWildcard(t *testing.T) {
	svcs := []store.DesiredService{
		{Name: "a", Domains: []string{"a.example.com", "b.example.com", "solo.other.org", "none.test"}},
	}
	g := buildTopologyGraph(svcs, nil, nil, nil)
	certs := []certificateStatus{
		{Domain: "*.example.com", SANs: []string{"*.example.com"}, Status: "healthy", Source: "acme", Kind: certflow.KindLetsEncrypt, Issuer: "R11"},
		{Domain: "solo.other.org", Status: "healthy", Source: "acme", Kind: certflow.KindInternal, Issuer: "Internal CA"},
	}
	applyTopologyFacts(&g, certs, nil)

	a := factsOf(g, "domain:a.example.com")
	if a.CertIssuer != "Let's Encrypt" || a.CertWildcard == nil || !*a.CertWildcard || *a.CertSharedCount != 2 {
		t.Fatalf("wildcard facts = %+v", a)
	}
	solo := factsOf(g, "domain:solo.other.org")
	if solo.CertIssuer != "" || *solo.CertWildcard || *solo.CertSharedCount != 1 {
		t.Fatalf("internal cert must expose no issuer: %+v", solo)
	}
	if f := factsOf(g, "domain:none.test"); f != nil {
		t.Fatalf("domain without a cert must have no facts, got %+v", f)
	}
	raw, _ := json.Marshal(g)
	for _, leak := range []string{"R11", "Internal CA"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("raw issuer %q leaked: %s", leak, raw)
		}
	}
}

func TestTopologyRoutingEdgePort(t *testing.T) {
	svcs := []store.DesiredService{
		{Name: "web", Port: 3000, Domains: []string{"w.example.com"}, DependsOn: []string{"x"}},
		{Name: "noport", Domains: []string{"n.example.com"}},
	}
	g := buildTopologyGraph(svcs, nil, nil, nil)
	for _, e := range g.Edges {
		switch e.From {
		case "domain:w.example.com":
			if e.Port == nil || *e.Port != 3000 || e.Protocol != "http" {
				t.Fatalf("web edge = %+v", e)
			}
		case "domain:n.example.com":
			if e.Port != nil || e.Protocol != "" {
				t.Fatalf("noport edge = %+v", e)
			}
		}
	}
}

func TestTopologyDeployFactsThroughHandler(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"done", "never"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: n, Image: "web:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
		if err := db.UpdateServiceProject(ctx, n, "proj_1"); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now().UTC().Add(-time.Hour)
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "d1", ServiceName: "done", Image: "i", Status: store.DeployAttemptStatusSucceeded, StartedAt: start}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "d2", ServiceName: "never", Image: "i", Status: store.DeployAttemptStatusFailed, StartedAt: start}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/projects/proj_1/topology", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var got topologyGraph
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if f := factsOf(got, "app:done"); f == nil || f.Deployed == nil || !*f.Deployed || f.LastDeployAt == nil {
		t.Fatalf("done facts = %+v", f)
	}
	if f := factsOf(got, "app:never"); f == nil || f.Deployed == nil || *f.Deployed {
		t.Fatalf("a failed deploy must not count as deployed: %+v", f)
	}
}

func TestTopologyWildcardFallbackSkipsUnreadableDomains(t *testing.T) {
	// Only the caller's own app is in the graph, so team B's domain has no node.
	svcs := []store.DesiredService{{Name: "mine", Domains: []string{"mine.team.test"}}}
	g := buildTopologyGraph(svcs, nil, nil, nil)
	certs := []certificateStatus{
		{Domain: "*.team.test", SANs: []string{"*.team.test"}, Status: "healthy", Source: "acme", Kind: certflow.KindLetsEncrypt},
		{Domain: "theirs.team.test", Status: "healthy", Source: "acme", Kind: certflow.KindLetsEncrypt},
	}
	applyTopologyFacts(&g, certs, nil)
	f := factsOf(g, "domain:mine.team.test")
	if f == nil || f.CertSharedCount == nil || *f.CertSharedCount != 1 {
		t.Fatalf("shared count must only count visible domains: %+v", f)
	}
	raw, _ := json.Marshal(g)
	if strings.Contains(string(raw), "theirs") {
		t.Fatalf("unreadable domain leaked: %s", raw)
	}
}

func TestTopologyDeployFactsRespectVisibility(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	for _, app := range []string{appA, appB} {
		if err := f.db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "dep_" + app, ServiceName: app, Image: "i", Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now().UTC().Add(-time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	restricted := storeUserWithAbilitiesForTest(t, f.db, "restricted@deploy.test", []string{AbilityRead})
	if err := f.db.CreateRole(ctx, store.Role{ID: "role_deploy_vis", Name: "vis", Abilities: []string{AbilityRead}, Visibility: store.RoleVisibilityGranted}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetUserRole(ctx, restricted.ID, "role_deploy_vis"); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetUserEnvironmentGrants(ctx, restricted.ID, []string{envA}); err != nil {
		t.Fatal(err)
	}
	root := storeUserWithAbilitiesForTest(t, f.db, "root@deploy.test", []string{AbilityRoot})

	fetch := func(cookie *http.Cookie) topologyGraph {
		t.Helper()
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/topology", ""))
		var g topologyGraph
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &g); err != nil {
				t.Fatal(err)
			}
		}
		return g
	}
	all := fetch(sessionCookieForTest(t, f.rt, root.ID))
	if a, b := factsOf(all, "app:"+appA), factsOf(all, "app:"+appB); a == nil || a.Deployed == nil || b == nil || b.Deployed == nil {
		t.Fatalf("root must see deploy facts for both apps: %+v %+v", a, b)
	}
	// A restricted caller and a team member see no facts for apps they cannot read.
	for name, cookie := range map[string]*http.Cookie{
		"restricted": sessionCookieForTest(t, f.rt, restricted.ID),
		"team":       f.cookies[store.TeamRoleDeveloper],
	} {
		g := fetch(cookie)
		if factsOf(g, "app:"+appB) != nil {
			t.Fatalf("%s saw facts for team B app", name)
		}
		for _, n := range g.Nodes {
			if n.ID == "app:"+appB {
				t.Fatalf("%s saw team B node", name)
			}
		}
	}
}
