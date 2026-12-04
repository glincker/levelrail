package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/network"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestAppEgressReportReadsSavedCountersAfterRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "levelrail.db")
	open := func() *store.DB {
		db, err := store.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	db := open()
	seedWebAppForTest(t, db)
	if err := db.UpdateServiceEgressPolicy(ctx, "web", &store.ServiceEgressPolicy{
		Mode: store.EgressModeAllowlist, Allow: []store.ServiceEgressAllow{{Host: "api.example.com", Port: 443}},
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	first, last := now.Add(-5*time.Hour), now.Add(-time.Hour)
	if err := db.AppendEgressDryRun(ctx, []store.EgressDryRunRecord{
		{App: "web", QName: "tracker.bad.test.", Reason: network.ReasonRefused, SeenAt: first},
		{App: "web", QName: "tracker.bad.test.", Reason: network.ReasonRefused, SeenAt: last},
		{App: "web", QName: "api.example.com.", Reason: network.ReasonForwarded, SeenAt: last},
		{App: "web", QName: "db.acme.", Reason: network.ReasonLocalRecord, SeenAt: last},
		{App: "web", QName: "stale.test.", Reason: network.ReasonRefused, SeenAt: now.Add(-30 * time.Hour)},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db = open()
	t.Cleanup(func() { _ = db.Close() })
	rt := NewRouter(discardLogger(), testBrand(), db)
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	cookie := loginTestSession(t, rt, db)
	privacy := network.QueryPrivacyNamesOnly
	rt.SetDNSQueryLog(network.NewQueryLog(network.QueryLogConfig{
		Enabled: func() bool { return true }, Privacy: func() string { return privacy },
	}))
	rt.SetEgressDryRunLog(db)
	flushed := 0
	rt.SetEgressDryRunFlush(func(context.Context) error { flushed++; return nil })
	get := func() egressReportResponse {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/egress-report", ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
		var out egressReportResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := get(); out.RetentionHours != 0 || out.WindowStart != nil || len(out.Names) != 0 || flushed != 0 {
		t.Fatalf("retention 0 reads memory only: %+v flushed=%d", out, flushed)
	}
	setRetention := func(hours int) {
		if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyDNSQueryLogRetention, json.RawMessage(strconv.Itoa(hours)), "test"); err != nil {
			t.Fatal(err)
		}
	}
	setRetention(24)
	out := get()
	if out.RetentionHours != 24 || out.WindowStart == nil || flushed != 1 || len(out.Names) != 2 {
		t.Fatalf("saved report = %+v flushed=%d", out, flushed)
	}
	if n := out.Names[0]; n.Name != "tracker.bad.test" || n.Count != 2 || !n.WouldDeny || !n.FirstSeen.Equal(first) || !n.LastSeen.Equal(last) {
		t.Fatalf("tracker = %+v", n)
	}
	setRetention(2)
	if n := get().Names; len(n) != 2 || n[0].Count != 1 {
		t.Fatalf("shorter retention should trim at once: %+v", n)
	}
	privacy = network.QueryPrivacyCountersOnly
	if out := get(); len(out.Names) != 0 || out.Message == "" {
		t.Fatalf("counters_only must hide saved names: %+v", out)
	}
}
