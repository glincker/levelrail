package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Tests change state between two feed reads, so the cache is off unless a test turns it on.
func init() { _ = os.Setenv("APP_ATTENTION_FEED_CACHE_SECONDS", "0") }

func setAttentionCache(t testing.TB, rt *Router, seconds int) {
	t.Helper()
	if _, err := rt.runtimeSettings.Set(context.Background(), runtimesettings.KeyAttentionFeedCacheSeconds,
		json.RawMessage(strconv.Itoa(seconds)), "test"); err != nil {
		t.Fatal(err)
	}
}

func disableAttentionCache(t testing.TB, rt *Router) { setAttentionCache(t, rt, 0) }

type countingDatabaseList struct {
	DatabaseStore
	calls atomic.Int32
}

func (c *countingDatabaseList) ListDesiredDatabases(ctx context.Context) ([]store.DesiredDatabase, error) {
	c.calls.Add(1)
	return c.DatabaseStore.ListDesiredDatabases(ctx)
}

func seedUnprotectedVolume(t *testing.T, db *store.DB, name string) {
	t.Helper()
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{
		Name: name, Image: "nginx:1", Port: 80, Volumes: []store.ServiceVolume{{Name: "data", ContainerPath: "/data"}},
	}); err != nil {
		t.Fatal(err)
	}
}

func unprotectedDetail(items []attention.Item) string {
	for _, it := range items {
		if it.Kind == kindBackupUnprotected {
			return it.Detail
		}
	}
	return ""
}

func TestAttentionCache_SecondCallReadsNothing(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	setAttentionCache(t, rt, 60)
	// A stale advisor cache starts a background refresh that lists databases at any later moment.
	rt.advisor.mu.Lock()
	rt.advisor.at = time.Now()
	rt.advisor.mu.Unlock()
	counted := &countingDatabaseList{DatabaseStore: rt.databases}
	rt.databases = counted
	fetchFeed(t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/attention/feed", ""))
	// The first feed starts a background advisor refresh that lists databases too.
	waitAdvisorRefresh()
	first := counted.calls.Load()
	if first == 0 {
		t.Fatal("feed did not read databases")
	}
	fetchFeed(t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/attention/feed", ""))
	if got := counted.calls.Load(); got != first {
		t.Fatalf("database reads = %d after second call, want %d", got, first)
	}
}

func TestAttentionCache_ScopesNeverShare(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	setAttentionCache(t, rt, 60)
	seedUnprotectedVolume(t, db, "app-00000")
	seedUnprotectedVolume(t, db, "app-00001")
	read := seedMatrixToken(t, db, "reader-tok", []string{AbilityRead})
	scoped := seedMatrixToken(t, db, "scoped-tok", []string{AbilityRead})
	attachTestPolicy(t, db, "hide-one", "Deny", "read", "app:app-00000", store.PrincipalTypeToken, "scoped-tok")

	as := func(token string) string {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/attention/feed", nil)
		bearer(token)(req)
		return unprotectedDetail(fetchFeed(t, rt, req))
	}
	full := unprotectedDetail(fetchFeed(t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/attention/feed", "")))
	if !strings.Contains(full, "app-00000") || !strings.Contains(as(read), "app-00000") {
		t.Fatalf("unrestricted callers must see both apps: %q", full)
	}
	if got := as(scoped); strings.Contains(got, "app-00000") || !strings.Contains(got, "app-00001") {
		t.Fatalf("scoped caller saw %q", got)
	}
	// A policy attached inside the TTL changes the key, so the old answer is not reused.
	attachTestPolicy(t, db, "hide-two", "Deny", "read", "app:app-00001", store.PrincipalTypeToken, "reader-tok")
	if got := as(read); strings.Contains(got, "app-00001") {
		t.Fatalf("stale scope reused after a policy change: %q", got)
	}
}

func TestDomainOwners_RouteHeadsMatchFullRows(t *testing.T) {
	_, db := newTestRouter(t)
	ctx := context.Background()
	for _, svc := range []store.DesiredService{
		{Name: "web", Image: "img:1", Port: 80, Domains: []string{"w.example.com"}},
		{Name: "api", Image: "img:1", Port: 80},
		{Name: "web" + store.CanaryServiceSuffix, Image: "img:1", Port: 80, Domains: []string{"c.example.com"}},
	} {
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
	}
	full, err := db.ListDesiredServices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	heads, err := db.ListServiceRouteHeads(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pick := func(in []store.DesiredService) []store.DesiredService {
		var out []store.DesiredService
		for _, s := range in {
			out = append(out, store.DesiredService{Name: s.Name, AppID: s.AppID, NodeID: s.NodeID, EnvironmentID: s.EnvironmentID,
				Domains: s.Domains, Port: s.Port, HostPort: s.HostPort, BindAddress: s.BindAddress, PublishedPorts: s.PublishedPorts})
		}
		return out
	}
	if !reflect.DeepEqual(pick(full), pick(heads)) {
		t.Fatalf("heads differ from full rows:\n%+v\n%+v", pick(full), pick(heads))
	}
}

type failingDatabaseList struct {
	DatabaseStore
	calls atomic.Int32
}

func (f *failingDatabaseList) ListDesiredDatabases(context.Context) ([]store.DesiredDatabase, error) {
	f.calls.Add(1)
	return nil, errors.New("store down")
}

func feedIncomplete(t *testing.T, rt *Router, req *http.Request) bool {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("feed status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var out attentionFeedResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Incomplete
}

func TestAttentionFeed_FailedReadMarksIncompleteOnCacheHitToo(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	// A stale advisor cache starts a background refresh that lists databases at any later moment.
	rt.advisor.mu.Lock()
	rt.advisor.at = time.Now()
	rt.advisor.mu.Unlock()
	feed := func() bool {
		return feedIncomplete(t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/attention/feed", ""))
	}
	if feed() {
		t.Fatal("a feed with every source read must not be incomplete")
	}
	waitAdvisorRefresh()

	setAttentionCache(t, rt, 60)
	failing := &failingDatabaseList{DatabaseStore: rt.databases}
	rt.databases = failing
	if !feed() {
		t.Fatal("a failed database read must mark the feed incomplete")
	}
	waitAdvisorRefresh()
	reads := failing.calls.Load()
	if !feed() {
		t.Fatal("the cached answer lost the incomplete flag")
	}
	if got := failing.calls.Load(); got != reads {
		t.Fatalf("database reads = %d after the second call, want %d from the cache", got, reads)
	}
}

type failingBackupHistory struct{ BackupHistoryStore }

func (failingBackupHistory) ListBackupHistory(context.Context, string, int, *time.Time) ([]store.BackupHistory, error) {
	return nil, errors.New("store down")
}

func TestAttentionBackupItems_FailedHistoryReadIsCounted(t *testing.T) {
	rt, _ := newTestRouter(t)
	rt.backupHistory = failingBackupHistory{rt.backupHistory}
	before := rt.attentionReadFailures.Load()
	rt.backupVerifyFailedItem(t.Context(), "db")
	rt.backupOverdueItem(t.Context(), store.DesiredDatabase{Name: "db", BackupSchedule: "0 0 * * *"}, time.Hour, time.Now())
	if got := rt.attentionReadFailures.Load() - before; got != 2 {
		t.Fatalf("counted failures = %d, want 2", got)
	}
}
