package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestBuildIncidentCaseMasksIdentifiers(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	resolved := start.Add(10 * time.Minute)
	inc := store.InternalStatusIncident{
		StatusIncident:         store.StatusIncident{ID: "i1", Title: "shop-api down on shop.example.com", StartsAt: start},
		StatusIncidentInternal: store.StatusIncidentInternal{Source: "monitor", SourceRef: "mon1", InternalResolvedAt: &resolved},
	}
	entries := []store.IncidentTimelineEntry{{Status: "investigating", Author: "dana", Body: "shop-api cannot reach 10.0.0.7, ops@example.com told; shop fine", CreatedAt: start.Add(time.Minute)}}
	pm := &store.IncidentPostmortem{RootCause: "Shop-API lost 10.0.0.7", ActionItems: []string{"watch orders-db"}}
	m := newCaseMasker(map[string]string{"shop": "app", "shop-api": "app", "orders-db": "db"})

	got := buildIncidentCase(inc, entries, nil, pm, m)

	all := got.Title + got.Events[0].Note + got.Expected.RootCause + got.Expected.ActionItems[0] + got.Alerts[0].Ref
	for _, leak := range []string{"shop", "Shop", "10.0.0.7", "example.com", "ops@", "orders-db", "mon1", "dana"} {
		if strings.Contains(all, leak) {
			t.Errorf("%q leaked into %q", leak, all)
		}
	}
	if got.Events[0].OffsetSeconds != 60 || got.DurationSeconds != 600 {
		t.Errorf("offset %d duration %d", got.Events[0].OffsetSeconds, got.DurationSeconds)
	}
	// One name keeps one placeholder across fields, whatever its case.
	name := strings.Fields(got.Title)[0]
	ip := m.placeholder("ip", "10.0.0.7")
	if !strings.HasPrefix(got.Events[0].Note, name) || !strings.Contains(got.Expected.RootCause, name) || !strings.Contains(got.Expected.RootCause, ip) {
		t.Errorf("placeholders are not stable: %q %q %q", got.Title, got.Events[0].Note, got.Expected.RootCause)
	}
}

func TestIncidentCaseNeedsResolved(t *testing.T) {
	rt, db, cookie := newStatusRouter(t, 100)
	rt.SetIncidents(db, 200)
	seedInternalIncident(t, db, "case1")
	path := "/api/v1/incidents/case1/case"
	if rec := apiDo(t, rt, cookie, http.MethodGet, path, ""); rec.Code != http.StatusConflict {
		t.Fatalf("open incident = %d, want 409", rec.Code)
	}
	if rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/incidents/case1/resolve", ""); rec.Code != http.StatusOK {
		t.Fatalf("resolve = %d", rec.Code)
	}
	rec := apiDo(t, rt, cookie, http.MethodGet, path, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), incidentCaseSchema) {
		t.Fatalf("case = %d %s", rec.Code, rec.Body.String())
	}
}

func TestIncidentCaseMasksEveryNameKind(t *testing.T) {
	rt, db, _ := newStatusRouter(t, 100)
	ctx := context.Background()
	if err := db.SaveNode(ctx, store.Node{ID: "n1", Name: "edge-box", Status: store.NodeStatusOnline}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateUser(ctx, store.User{ID: "u9", Email: "jose@example.com", DisplayName: "José"}); err != nil {
		t.Fatal(err)
	}
	names, err := rt.incidentCaseNames(httptest.NewRequest(http.MethodGet, "/", nil))
	if err != nil {
		t.Fatal(err)
	}
	names["Billing (EU)"] = "project"
	got := newCaseMasker(names).text("José moved Billing (EU) off edge-box")
	for _, leak := range []string{"José", "Billing", "edge-box"} {
		if strings.Contains(got, leak) {
			t.Errorf("%q leaked into %q", leak, got)
		}
	}
}
