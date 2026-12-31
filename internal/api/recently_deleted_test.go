package api

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

func TestRecentlyDeleted_RestoreApp(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000, Env: map[string]string{"A": "b"}}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	do := func(method, target string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, target, `{"confirm":"web"}`))
		return rec
	}
	if rec := do(http.MethodDelete, "/api/v1/apps/web"); rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, body = %s", rec.Code, rec.Body.String())
	}
	list := do(http.MethodGet, "/api/v1/recently-deleted")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"name":"web"`) {
		t.Fatalf("list = %d %s, want the deleted app", list.Code, list.Body.String())
	}
	if rec := do(http.MethodPost, "/api/v1/recently-deleted/app/web/restore"); rec.Code != http.StatusOK {
		t.Fatalf("restore status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got, err := db.GetDesiredService(ctx, "web")
	if err != nil || got.Image != "levelrail/web:1" || got.Env["A"] != "b" {
		t.Fatalf("restored app = %+v, err = %v", got, err)
	}
	if rec := do(http.MethodPost, "/api/v1/recently-deleted/app/web/restore"); rec.Code != http.StatusNotFound {
		t.Fatalf("second restore status = %d, want 404", rec.Code)
	}
}

func TestRecentlyDeleted_SweepDropsExpired(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	old := store.RecentlyDeleted{Kind: store.RecentlyDeletedApp, Name: "old", Snapshot: "{}", DeletedAt: time.Now().Add(-30 * 24 * time.Hour)}
	fresh := store.RecentlyDeleted{Kind: store.RecentlyDeletedApp, Name: "fresh", Snapshot: "{}"}
	for _, e := range []store.RecentlyDeleted{old, fresh} {
		if err := db.AddRecentlyDeleted(ctx, e); err != nil {
			t.Fatalf("add: %v", err)
		}
	}
	if n, err := rt.SweepRecentlyDeleted(ctx, time.Now()); err != nil || n != 1 {
		t.Fatalf("sweep = %d, %v, want 1 dropped", n, err)
	}
	if _, err := db.GetRecentlyDeleted(ctx, store.RecentlyDeletedApp, "fresh"); err != nil {
		t.Fatalf("fresh entry gone: %v", err)
	}
}

// Only the delete's own choice removes DNS records when the undo window ends, never an app label.
func TestSweepRecentlyDeleted_DNSNeedsTheDeleteChoice(t *testing.T) {
	for _, tc := range []struct {
		name, query string
		wantRecords int
	}{
		{"label alone keeps the record", "", 1},
		{"remove_dns removes it", "?remove_dns=true", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGoLiveFixture(t, "203.0.113.5")
			f.setPolicy(t, `{"auto_dns":true}`)
			seedAppWithDomains(t, f.db)
			f.patchDomains(t, `{"add":["app.example.com"]}`)
			ctx := context.Background()
			svc, err := f.db.GetDesiredService(ctx, "web")
			if err != nil {
				t.Fatal(err)
			}
			svc.Labels = map[string]string{undoRemoveDNSLabel: "true"}
			if err := f.db.SaveDesiredService(ctx, *svc); err != nil {
				t.Fatal(err)
			}
			if rec := apiDo(t, f.rt, f.cookie, http.MethodDelete, "/api/v1/apps/web"+tc.query, ""); rec.Code >= 300 {
				t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
			}
			if n, err := f.rt.SweepRecentlyDeleted(ctx, time.Now().AddDate(1, 0, 0)); err != nil || n != 1 {
				t.Fatalf("sweep = %d, %v, want 1", n, err)
			}
			own := 0
			for _, r := range f.mgr.recs {
				if r.RR().Data == "203.0.113.5" {
					own++
				}
			}
			if own != tc.wantRecords {
				t.Errorf("records = %d, want %d", own, tc.wantRecords)
			}
		})
	}
}

// An entry from before the undo marks keeps its DNS, and the sweep says which names to look at.
func TestSweepRecentlyDeleted_OldEntryWarnsAboutKeptDNS(t *testing.T) {
	rt, db := newTestRouter(t)
	var logs bytes.Buffer
	rt.logger = slog.New(slog.NewTextHandler(&logs, nil))
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "other", Image: "i:1", Port: 80, Domains: []string{"taken.example.com"}}); err != nil {
		t.Fatal(err)
	}
	const label = `"Labels":{"` + undoRemoveDNSLabel + `":"true"}`
	for name, snapshot := range map[string]string{
		"old":     `{"Name":"old","Domains":["old.example.com","taken.example.com"],` + label + `}`,
		"plain":   `{"Name":"plain","Domains":["plain.example.com"]}`,
		"current": `{"Name":"current","Domains":["current.example.com"],` + label + `,"undo":{}}`,
	} {
		e := store.RecentlyDeleted{Kind: store.RecentlyDeletedApp, Name: name, Snapshot: snapshot, DeletedAt: time.Now().Add(-30 * 24 * time.Hour)}
		if err := db.AddRecentlyDeleted(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := rt.SweepRecentlyDeleted(ctx, time.Now()); err != nil || n != 3 {
		t.Fatalf("sweep = %d, %v, want 3", n, err)
	}
	if got := logs.String(); strings.Count(got, "dns records of a deleted app were kept") != 1 || !strings.Contains(got, "old.example.com") {
		t.Errorf("log = %s, want one warning naming old.example.com", got)
	}
	for _, d := range []string{"taken.example.com", "plain.example.com", "current.example.com"} {
		if strings.Contains(logs.String(), d) {
			t.Errorf("log names %s: %s", d, logs.String())
		}
	}
}

type failListDeletedStore struct{ *store.DB }

func (failListDeletedStore) ListRecentlyDeleted(context.Context) ([]store.RecentlyDeleted, error) {
	return nil, errors.New("list failed")
}

func TestSweepRecentlyDeleted_ListFailurePurgesNothing(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	old := store.RecentlyDeleted{Kind: store.RecentlyDeletedApp, Name: "old", Snapshot: "{}", DeletedAt: time.Now().Add(-30 * 24 * time.Hour)}
	if err := db.AddRecentlyDeleted(ctx, old); err != nil {
		t.Fatalf("add: %v", err)
	}
	rt.apps = failListDeletedStore{db}
	if n, err := rt.SweepRecentlyDeleted(ctx, time.Now()); err == nil || n != 0 {
		t.Fatalf("sweep = %d, %v, want 0 and an error", n, err)
	}
	if _, err := db.GetRecentlyDeleted(ctx, store.RecentlyDeletedApp, "old"); err != nil {
		t.Fatalf("expired entry purged despite the failed list: %v", err)
	}
}

type purgeNetRuntime struct {
	docker.Runtime
	present []docker.NetworkDetail
	removed []string
}

func (f *purgeNetRuntime) DescribeNetworks(context.Context, string) ([]docker.NetworkDetail, error) {
	return f.present, nil
}

func (f *purgeNetRuntime) RemoveNetworkIfEmpty(_ context.Context, name string) (bool, error) {
	f.removed = append(f.removed, name)
	return true, nil
}

func (f *purgeNetRuntime) NetworkPoolUsage(context.Context) (docker.PoolUsage, error) {
	return docker.PoolUsage{}, nil
}

func TestRecentlyDeleted_PurgeRemovesAppNetwork(t *testing.T) {
	t.Parallel()
	name := application.NetworkName("", "app-web")
	for _, tt := range []struct {
		label    string
		attached int
		sibling  bool
		want     int
		sweep    bool
	}{
		{"empty network", 0, false, 1, false},
		{"container attached", 1, false, 0, false},
		{"group still has a service", 0, true, 0, false},
		{"expired sweep, empty network", 0, false, 1, true},
		{"expired sweep, container attached", 1, false, 0, true},
	} {
		t.Run(tt.label, func(t *testing.T) {
			rt, db := newTestRouter(t)
			cookie := loginTestSession(t, rt, db)
			ctx := context.Background()
			if err := db.SaveApp(ctx, store.App{ID: "app-web", Name: "web"}); err != nil {
				t.Fatalf("seed app: %v", err)
			}
			if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000, AppID: "app-web"}); err != nil {
				t.Fatalf("seed: %v", err)
			}
			do := func(method, target string) *httptest.ResponseRecorder {
				rec := httptest.NewRecorder()
				rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, target, `{"confirm":"web"}`))
				return rec
			}
			if rec := do(http.MethodDelete, "/api/v1/apps/web"); rec.Code != http.StatusNoContent {
				t.Fatalf("delete status = %d, body = %s", rec.Code, rec.Body.String())
			}
			if tt.sibling {
				if err := db.SaveApp(ctx, store.App{ID: "app-web", Name: "web"}); err != nil {
					t.Fatalf("seed app again: %v", err)
				}
				if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web-db", Image: "levelrail/db:1", Port: 5432, AppID: "app-web"}); err != nil {
					t.Fatalf("seed sibling: %v", err)
				}
			}
			// The network is what the delete left behind.
			fake := &purgeNetRuntime{present: []docker.NetworkDetail{{Name: name, Attached: tt.attached}}}
			rt.execRuntime = func(string) (docker.Runtime, error) { return fake, nil }
			if tt.sweep {
				if _, err := rt.SweepRecentlyDeleted(ctx, time.Now().AddDate(10, 0, 0)); err != nil {
					t.Fatalf("sweep: %v", err)
				}
			} else if rec := do(http.MethodDelete, "/api/v1/recently-deleted/app/web"); rec.Code != http.StatusOK {
				t.Fatalf("purge status = %d, body = %s", rec.Code, rec.Body.String())
			}
			if len(fake.removed) != tt.want {
				t.Fatalf("removed = %v, want %d", fake.removed, tt.want)
			}
		})
	}
}
