package cloudflarehub

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type syncFake struct {
	mu      sync.Mutex
	r1      string
	r2gone  bool
	limited bool
}

func (f *syncFake) handler(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.URL.Path {
	case "/zones":
		_, _ = fmt.Fprint(w, `{"success":true,"result":[{"id":"z1","name":"example.com","status":"active","plan":{"name":"Free"},"name_servers":["a.ns"]}],"result_info":{"page":1,"total_pages":1}}`)
	case "/zones/z1/settings":
		_, _ = fmt.Fprint(w, `{"success":true,"result":[{"id":"ssl","value":"full"}]}`)
	case "/zones/z1/dns_records":
		if f.limited {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if r.URL.Query().Get("page") == "2" {
			if f.r2gone {
				_, _ = fmt.Fprint(w, `{"success":true,"result":[],"result_info":{"page":2,"total_pages":2}}`)
				return
			}
			_, _ = fmt.Fprint(w, `{"success":true,"result":[{"id":"r2","type":"A","name":"b.example.com","content":"1.1.1.2","ttl":300,"modified_on":"m1"}],"result_info":{"page":2,"total_pages":2}}`)
			return
		}
		_, _ = fmt.Fprintf(w, `{"success":true,"result":[{"id":"r1","type":"A","name":"a.example.com","content":%q,"ttl":300,"comment":"x managed-by: levelrail","modified_on":"m-%s"}],"result_info":{"page":1,"total_pages":2}}`, f.r1, f.r1)
	case "/accounts/acc/cfd_tunnel":
		_, _ = fmt.Fprint(w, `{"success":true,"result":[{"id":"t1","name":"edge","status":"healthy","connections":[{"id":"c1","colo_name":"AMS"}]}],"result_info":{"page":1,"total_pages":1}}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestSyncPagingManagedByDriftAndResolve(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	fake := &syncFake{r1: "1.1.1.1"}
	srv := httptest.NewServer(http.HandlerFunc(fake.handler))
	t.Cleanup(srv.Close)
	sc := store.HubScope{Org: "org1", Provider: Provider}
	s := &Syncer{Store: db, Console: NewConsole("tok").WithBase(srv.URL).WithSleep(func(time.Duration) {}), Scope: sc, AccountID: "acc"}

	runs := s.Run(ctx, "b1", nil)
	for _, r := range runs {
		if r.Status != store.HubSyncSuccess {
			t.Fatalf("%s: %s %s", r.Kind, r.Status, r.Error)
		}
	}
	items, total, _ := db.ListHubInventory(ctx, sc, store.HubInventoryFilter{Kind: KindDNSRecords})
	if total != 2 {
		t.Fatalf("paging: want 2 records, got %d", total)
	}
	owners := map[string]string{}
	for _, it := range items {
		owners[it.ExternalID] = it.ManagedBy
	}
	if owners["r1"] != store.HubManagedLevelrail || owners["r2"] != store.HubManagedExternal {
		t.Fatalf("managed_by: %v", owners)
	}
	if counts, _, _ := db.HubInventoryCounts(ctx, sc); counts[KindTunnels].Healthy != 1 {
		t.Fatalf("tunnel health: %+v", counts)
	}

	fake.mu.Lock()
	fake.r1 = "9.9.9.9"
	fake.mu.Unlock()
	s.Run(ctx, "b2", []string{KindDNSRecords})
	r1, _ := db.GetHubInventory(ctx, sc, KindDNSRecords, "r1")
	if r1.DriftState != store.HubDriftChanged || len(r1.DriftBefore) == 0 || len(r1.DriftAfter) == 0 {
		t.Fatalf("changed drift: %+v", r1)
	}
	if err := db.IgnoreHubDrift(ctx, sc, KindDNSRecords, "r1"); err != nil {
		t.Fatal(err)
	}
	s.Run(ctx, "b3", []string{KindDNSRecords})
	if r1, _ = db.GetHubInventory(ctx, sc, KindDNSRecords, "r1"); r1.DriftState != store.HubDriftIgnored {
		t.Fatalf("ignored must stay ignored: %s", r1.DriftState)
	}
	if err := db.AdoptHubDrift(ctx, sc, KindDNSRecords, "r1", time.Now()); err != nil {
		t.Fatal(err)
	}
	if r1, _ = db.GetHubInventory(ctx, sc, KindDNSRecords, "r1"); r1.DriftState != store.HubDriftNone {
		t.Fatalf("adopt clears drift: %s", r1.DriftState)
	}

	// An owned record that disappears is drift; an external one just leaves the list.
	_ = db.MarkHubManaged(ctx, sc, KindDNSRecords, "r2", time.Now())
	s.Run(ctx, "b4", []string{KindDNSRecords})
	fake.mu.Lock()
	fake.r2gone = true
	fake.mu.Unlock()
	s.Run(ctx, "b5", []string{KindDNSRecords})
	if r2, _ := db.GetHubInventory(ctx, sc, KindDNSRecords, "r2"); r2.DriftState != store.HubDriftDeleted {
		t.Fatalf("deleted drift: %+v", r2)
	}

	// A rate limit records a partial run and removes nothing.
	fake.mu.Lock()
	fake.limited = true
	fake.mu.Unlock()
	run := s.Run(ctx, "b6", []string{KindDNSRecords})[0]
	if run.Status != store.HubSyncPartial {
		t.Fatalf("want partial, got %s", run.Status)
	}
	if _, total, _ = db.ListHubInventory(ctx, sc, store.HubInventoryFilter{Kind: KindDNSRecords}); total != 2 {
		t.Fatalf("rate limit must keep rows, got %d", total)
	}
	if other, _, _ := db.ListHubInventory(ctx, store.HubScope{Org: "org2", Provider: Provider}, store.HubInventoryFilter{}); len(other) != 0 {
		t.Fatal("inventory leaked across orgs")
	}
}
