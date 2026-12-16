package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/hubs"
)

type invFakeHub struct {
	id   string
	rows []hubs.InventoryRow
	err  error
}

func (f invFakeHub) ID() string                             { return f.id }
func (f invFakeHub) Status(context.Context, bool) hubStatus { return hubStatus{ID: f.id} }
func (f invFakeHub) InventoryKinds() []string               { return []string{"servers"} }
func (f invFakeHub) Sync(context.Context) error             { return hubs.ErrUnsupported }
func (f invFakeHub) Drift(context.Context) (int, error)     { return 0, hubs.ErrUnsupported }
func (f invFakeHub) NormalizedInventory(context.Context) ([]hubs.InventoryRow, error) {
	return f.rows, f.err
}

func TestHubsInventoryPartialResultsAndFilters(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	cost := 6.0
	good := invFakeHub{id: "alpha", rows: []hubs.InventoryRow{
		{Hub: "alpha", Kind: hubs.KindServer, ID: "1", Name: "web", Region: "fsn1", State: "running", Labels: map[string]string{hubs.LabelApp: "shop"}, MonthlyCost: &cost},
		{Hub: "alpha", Kind: hubs.KindVolume, ID: "2", Name: "data", Region: "fsn1", Labels: map[string]string{}},
	}}
	reg := hubs.NewRegistry()
	reg.Register(good)
	reg.Register(invFakeHub{id: "beta", err: errors.New("upstream said secret-token")})
	hubRegistries.Store(rt, reg)

	rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/hubs/inventory", "")
	var out hubInventoryResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if len(out.Items) != 2 || out.Total != 2 || rec.Header().Get("X-Total-Count") != "2" {
		t.Fatalf("items: %+v", out)
	}
	if len(out.Errors) != 1 || out.Errors[0].Hub != "beta" || out.Errors[0].Error != "inventory could not be read" {
		t.Fatalf("errors: %+v", out.Errors)
	}
	if out.Summary.ByHub["alpha"] != 2 || out.Summary.MonthlyCost == nil || *out.Summary.MonthlyCost != 6 {
		t.Fatalf("summary: %+v", out.Summary)
	}

	rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/hubs/inventory?kind=volume&unlinked=true", "")
	out = hubInventoryResponse{}
	if json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Items) != 1 || out.Items[0].ID != "2" {
		t.Fatalf("filtered: %s", rec.Body)
	}
}
