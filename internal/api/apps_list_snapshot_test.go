package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// Two callers of different rights sharing one snapshot must each see only their own apps.
func TestListSnapshot_CallersDoNotShareResults(t *testing.T) {
	f := newTeamFixture(t)
	h := f.rt.Handler()
	admin := loginTestSession(t, f.rt, f.db)
	member := f.cookies[allTeamRoles[len(allTeamRoles)-1]]
	// The summary is instance wide, so its narrower caller is a default team reader with a Deny.
	reader := storeUserWithAbilitiesForTest(t, f.db, "reader@example.com", []string{AbilityRead})
	attachTestPolicy(t, f.db, "hide-b", "Deny", AbilityRead, "app:"+appB, store.PrincipalTypeUser, reader.ID)
	narrowed := sessionCookieForTest(t, f.rt, reader.ID)
	ctx := withListSnapshot(context.Background())
	get := func(c *http.Cookie, path string) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil).WithContext(ctx)
		req.AddCookie(c)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d %s", path, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	for _, path := range []string{"/api/v1/apps", "/api/v1/apps?status=deploying", "/api/v1/apps-summary"} {
		all := get(admin, path)
		caller := member
		if strings.HasSuffix(path, "summary") {
			caller = narrowed
		}
		own := get(caller, path)
		if strings.Contains(own, `"`+appB+`"`) {
			t.Errorf("GET %s as a narrower caller shows a hidden app: %s", path, own)
		}
		if strings.HasSuffix(path, "summary") && own == all {
			t.Errorf("GET %s gave both callers the same counts: %s", path, own)
		}
	}
	if !strings.Contains(get(admin, "/api/v1/apps"), `"`+appB+`"`) {
		t.Error("admin no longer sees every app after a narrower caller")
	}
}

func TestRunBounded_ReRaisesPanic(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("panic in a load was swallowed")
		}
	}()
	_ = runBounded(2, func() error { panic("boom") }, func() error { return nil })
}

type failOnceNodes struct {
	NodeStore
	calls int
}

func (n *failOnceNodes) ListNodes(ctx context.Context) ([]store.Node, error) {
	n.calls++
	if n.calls == 1 {
		return nil, errors.New("read failed")
	}
	return n.NodeStore.ListNodes(ctx)
}

func TestListSnapshot_FailedLoadIsNotKept(t *testing.T) {
	rt, _ := newTestRouter(t)
	nodes := &failOnceNodes{NodeStore: rt.nodes}
	rt.nodes = nodes
	ctx := context.Background()
	snap := &callerSnapshot{s: &listSnapshot{entries: map[string]*snapshotEntry{}}, caller: "c"}
	load := func() error {
		_, err := snapshotLoad(ctx, snap, "placement", func() (placementResolver, error) { return rt.placementResolverStrict(ctx) })
		return err
	}
	if load() == nil {
		t.Fatal("the failed node read was not reported")
	}
	for range 2 {
		if err := load(); err != nil {
			t.Fatal(err)
		}
	}
	if nodes.calls != 2 {
		t.Fatalf("node reads = %d, want one retry and then the kept value", nodes.calls)
	}
}

func TestCachedAppStatusBuckets_ScanPanicIsAnError(t *testing.T) {
	rt, _, _ := statusCacheRouter(t, "")
	rt.statusBuckets.scan = func(context.Context, []store.DesiredService) (map[string]string, error) { panic("boom") }
	if _, err := rt.cachedAppStatusBuckets(context.Background(), svcNames("a")); err == nil {
		t.Fatal("want an error from a panicking scan")
	}
}
