package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/store"
)

type hubStatusFake struct {
	CloudflareHubService
	st cloudflarehub.Status
}

func (f hubStatusFake) Status(context.Context) (cloudflarehub.Status, error) { return f.st, nil }

type hubInvFake struct {
	cloudflarehub.InventoryStore
	runs []store.HubSyncRun
}

func (f hubInvFake) LatestHubSyncRuns(context.Context, store.HubScope) ([]store.HubSyncRun, time.Time, error) {
	return f.runs, time.Time{}, nil
}

func (hubInvFake) HubInventoryCounts(context.Context, store.HubScope) (map[string]store.HubKindCount, int, error) {
	return map[string]store.HubKindCount{
		cloudflarehub.KindZones:   {Total: 2},
		cloudflarehub.KindTunnels: {Total: 3, Healthy: 1},
	}, 4, nil
}

func TestListHubsSummaryDegradedAndNoLeakForReadCaller(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rt.cloudflareHub = hubStatusFake{st: cloudflarehub.Status{Connected: true, Check: &cloudflarehub.Check{Status: cloudflarehub.StatusActive, Valid: true}}}
	rt.cloudflareInventory = hubInvFake{runs: []store.HubSyncRun{{Kind: "zones", Status: store.HubSyncError, Error: "secret-token upstream body"}}}

	rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/hubs", "")
	var out hubListResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Hubs) != 1 {
		t.Fatalf("root %d: %s", rec.Code, rec.Body)
	}
	h := out.Hubs[0]
	if h.Status != hubStatusDegraded || h.Error != "last inventory sync failed" || h.Summary["zones"] != 2 || h.Summary["drift_open"] != 4 || h.Summary["tunnels_healthy"] != 1 {
		t.Fatalf("root hub: %+v", h)
	}
	if strings.Contains(rec.Body.String(), "secret-token") {
		t.Fatalf("upstream text leaked: %s", rec.Body)
	}

	tok := mintAgent(t, rt, "reader", []string{AbilityRead}, agentIdentity{})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/hubs", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	out = hubListResponse{}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Hubs) != 1 {
		t.Fatalf("reader %d: %s", rec.Code, rec.Body)
	}
	if out.Hubs[0].Summary != nil || strings.Contains(rec.Body.String(), "summary") || strings.Contains(rec.Body.String(), "features") {
		t.Fatalf("reader got root-only fields: %s", rec.Body)
	}
	if got := tokenCheckLabel("upstream says <b>no</b>"); got != cloudflarehub.StatusInvalid {
		t.Fatalf("raw verify status passed through: %q", got)
	}
}

func TestListHubsCloudflareDisconnectedAndConnected(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	get := func() hubListResponse {
		rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/hubs", "")
		var out hubListResponse
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Hubs) != 1 {
			t.Fatalf("hubs %d: %s", rec.Code, rec.Body)
		}
		return out
	}

	h := get().Hubs[0]
	if h.ID != "cloudflare" || h.Connected || h.Status != hubStatusDisconnected || h.CheckedAt != nil || len(h.Features) != 0 {
		t.Fatalf("disconnected: %+v", h)
	}

	rt.cloudflareHub = hubStatusFake{st: cloudflarehub.Status{
		Connected: true, CheckedAt: time.Date(2026, 12, 13, 1, 2, 3, 0, time.UTC),
		Check: &cloudflarehub.Check{Status: cloudflarehub.StatusActive, Valid: true, Features: []cloudflarehub.Feature{
			{Feature: cloudflarehub.FeatureDNS, Enabled: true}, {Feature: cloudflarehub.FeatureR2},
		}},
	}}
	h = get().Hubs[0]
	if !h.Connected || h.Status != hubStatusOK || h.CheckedAt == nil || len(h.Features) != 1 || h.Features[0] != "dns" {
		t.Fatalf("connected: %+v", h)
	}
}

func TestGetHubKnownAndUnknown(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rt.cloudflareHub = hubStatusFake{st: cloudflarehub.Status{Connected: true, Check: &cloudflarehub.Check{Status: cloudflarehub.StatusActive, Valid: true}}}
	rt.cloudflareInventory = hubInvFake{}

	rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/hubs/cloudflare", "")
	var h hubStatus
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &h) != nil || h.ID != "cloudflare" || h.Summary["zones"] != 2 {
		t.Fatalf("root %d: %s", rec.Code, rec.Body)
	}

	tok := mintAgent(t, rt, "reader", []string{AbilityRead}, agentIdentity{})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/hubs/cloudflare", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "summary") {
		t.Fatalf("reader %d: %s", rec.Code, rec.Body)
	}

	rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/hubs/nope", "")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"hub_not_found"`) {
		t.Fatalf("unknown %d: %s", rec.Code, rec.Body)
	}
}
