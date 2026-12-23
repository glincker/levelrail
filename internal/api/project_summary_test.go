package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestBuildProjectSummaries_FieldsAndVisibility(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Hour)
	services := []store.DesiredService{
		{Name: "web", ProjectID: "p1", EnvironmentID: "e1", Image: "web:1", Port: 80},
		{Name: "secret-app", ProjectID: "p1", EnvironmentID: "e2", Image: "x:1", Port: 80},
	}
	databases := []store.DesiredDatabase{
		{Name: "main", ProjectID: "p1", Engine: store.EnginePostgres},
		{Name: "hidden-db", ProjectID: "p1", Engine: "redis"},
	}
	env := map[string]string{"e1": "production", "e2": "classified"}
	deploys := map[string]time.Time{"web": t0, "secret-app": t1}
	canApp := func(n string) bool { return n != "secret-app" }
	canDB := func(n string) bool { return n != "hidden-db" }

	got := buildProjectSummaries(services, databases, canApp, canDB, env, deploys, 3)["p1"]
	if !slices.Equal(got.Environments, []string{"production"}) {
		t.Fatalf("Environments = %v, want only production", got.Environments)
	}
	if got.LastDeployAt != t0.Format(time.RFC3339) {
		t.Fatalf("LastDeployAt = %q, want the visible app's time %q", got.LastDeployAt, t0.Format(time.RFC3339))
	}
	if slices.Contains(got.Stack, "redis") || !slices.Contains(got.Stack, store.EnginePostgres) {
		t.Fatalf("Stack = %v, want postgres and no hidden engine", got.Stack)
	}

	all := buildProjectSummaries(services, databases, func(string) bool { return true }, func(string) bool { return true }, env, deploys, 3)["p1"]
	if all.LastDeployAt != t1.Format(time.RFC3339) || len(all.Environments) != 2 {
		t.Fatalf("full view = %+v, want latest deploy across apps and both environments", all)
	}
	if got := buildProjectSummaries(services, databases, func(string) bool { return true }, func(string) bool { return true }, env, deploys, 1)["p1"]; len(got.Stack) != 1 {
		t.Fatalf("Stack cap = %v, want 1", got.Stack)
	}
}

func TestApplyTopologyFacts(t *testing.T) {
	g := topologyGraph{Nodes: []topologyNode{
		{ID: "domain:a.example.com", Kind: TopologyKindDomain, Label: "a.example.com"},
		{ID: "domain:b.example.com", Kind: TopologyKindDomain, Label: "b.example.com"},
	}}
	certs := []certificateStatus{{Domain: "a.example.com", Status: "expiring_soon", DaysLeft: 9, TLSOwner: "custom"}}
	applyTopologyFacts(&g, certs, map[string]int{"a.example.com": 2, "b.example.com": 0})

	var a, b, ing *topologyNode
	for i := range g.Nodes {
		switch g.Nodes[i].ID {
		case "domain:a.example.com":
			a = &g.Nodes[i]
		case "domain:b.example.com":
			b = &g.Nodes[i]
		case ingressNodeID:
			ing = &g.Nodes[i]
		}
	}
	if a.Facts == nil || a.Facts.CertSource != "own" || *a.Facts.DaysLeft != 9 || !*a.Facts.DNSOK || *a.Facts.DNSRecords != 2 {
		t.Fatalf("a facts = %+v", a.Facts)
	}
	if b.Facts == nil || b.Facts.CertSource != "" || *b.Facts.DNSOK {
		t.Fatalf("b facts = %+v, want dns only and no invented certificate", b.Facts)
	}
	if ing == nil || ing.Facts.State != "expiring_soon" || *ing.Facts.DaysLeft != 9 || len(g.Edges) != 2 {
		t.Fatalf("ingress = %+v edges = %v", ing, g.Edges)
	}

	empty := topologyGraph{Nodes: []topologyNode{{ID: "app:x", Kind: TopologyKindApp, Label: "x"}}}
	applyTopologyFacts(&empty, certs, nil)
	if len(empty.Nodes) != 1 {
		t.Fatalf("no domains must add no ingress node, got %+v", empty.Nodes)
	}
}

type countingDNSStore struct {
	managedDNSStore
	calls int
}

func (c *countingDNSStore) ListManagedDNSRecords(context.Context, string) ([]store.ManagedDNSRecord, error) {
	c.calls++
	return []store.ManagedDNSRecord{{}}, nil
}

func TestTopologyDNSCountsCap(t *testing.T) {
	ms := &countingDNSStore{}
	got := topologyDNSCounts(context.Background(), ms, []string{"a.io", "B.io", "c.io"}, 2)
	if ms.calls != 2 || len(got) != 2 || got["b.io"] != 1 {
		t.Fatalf("calls = %d counts = %v, want 2 lookups and none for c.io", ms.calls, got)
	}
}

func TestTopologyFactSourcesNoDomains(t *testing.T) {
	rt := &Router{}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	certs, dns := rt.topologyFactSources(r, topologyGraph{Nodes: []topologyNode{{ID: "app:x", Kind: TopologyKindApp}}})
	if certs != nil || dns != nil {
		t.Fatalf("no domain nodes must skip cert and dns work, got %v %v", certs, dns)
	}
}
