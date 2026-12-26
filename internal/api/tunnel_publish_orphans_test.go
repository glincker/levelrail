package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestOrphanedPublishedListsOnlyUnservedHosts(t *testing.T) {
	rt, db := newFixitRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.CreateStandaloneDomain(t.Context(), store.StandaloneDomain{Domain: "nas.example.com", Target: "127.0.0.1:3000"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetFixitSetting(t.Context(), store.TunnelPublishedSettingKey,
		`[{"hostname":"nas.example.com","app_id":"_standalone"},{"hostname":"gone.example.com","app_id":"deleted"}]`,
		"u", time.Now()); err != nil {
		t.Fatal(err)
	}
	rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/domains/published?orphaned=true", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list leftovers = %d %s", rec.Code, rec.Body)
	}
	var out tunnelPublishedList
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Published) != 1 || out.Published[0].Hostname != "gone.example.com" {
		t.Errorf("leftovers = %+v, want only gone.example.com", out.Published)
	}
	rec = doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/domains/unpublish",
		`{"app_id":"deleted","hostname":"gone.example.com","dry_run":true}`)
	if rec.Code != http.StatusOK {
		t.Errorf("preview removing a deleted app's address = %d %s", rec.Code, rec.Body)
	}
}
