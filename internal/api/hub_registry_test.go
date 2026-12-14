package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
)

type hubStatusFake struct {
	CloudflareHubService
	st cloudflarehub.Status
}

func (f hubStatusFake) Status(context.Context) (cloudflarehub.Status, error) { return f.st, nil }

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
