package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/store"
)

func TestCloudflareInventorySummaryAndDrift(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	sc := cloudflareScope()
	now := time.Now()
	in := func(id, name, ip string) store.HubInventoryInput {
		return store.HubInventoryInput{Kind: cloudflarehub.KindDNSRecords, ExternalID: id, ZoneID: "z1", Name: name, Data: map[string]any{"content": ip}, Marked: true}
	}
	if _, err := db.ApplyHubSync(ctx, sc, cloudflarehub.KindDNSRecords, []store.HubInventoryInput{in("r1", "a.example.com", "1.1.1.1")}, nil, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ApplyHubSync(ctx, sc, cloudflarehub.KindDNSRecords, []store.HubInventoryInput{in("r1", "a.example.com", "2.2.2.2")}, nil, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/inventory/summary", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"dns_records":1`) || !strings.Contains(rec.Body.String(), `"drift":1`) {
		t.Fatalf("summary %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/drift", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"field":"content"`) {
		t.Fatalf("drift %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/drift/tunnels/r1", `{"action":"revert"}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing object %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/drift/dns_records/r1", `{"action":"adopt"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"applied":true`) {
		t.Fatalf("adopt %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/inventory/summary", "")
	if !strings.Contains(rec.Body.String(), `"drift":0`) {
		t.Fatalf("drift not cleared: %s", rec.Body)
	}
}
