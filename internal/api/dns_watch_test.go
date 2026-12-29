package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/dnsstatus"
	"github.com/glincker/levelrail/internal/standalone"
	"github.com/glincker/levelrail/internal/store"
)

func newTestDNSWatcher(f *teamFixture) *dnsstatus.Watcher {
	return dnsstatus.NewWatcher(dnsstatus.WatchConfig{
		Store: dnsWatchStore{db: f.db},
		Check: func(context.Context, string, string) (dnsstatus.WatchState, error) {
			return dnsstatus.WatchWaitingDNS, nil
		},
		Settings: f.rt.dnsWatchSettings,
	})
}

func TestDNSWatch_RoutesFilterByAppVisibility(t *testing.T) {
	f := newTeamFixture(t)
	w := newTestDNSWatcher(f)
	ctx := context.Background()
	w.Register(ctx, appA, "a.example.test")
	w.Register(ctx, appB, "b.example.test")
	f.rt.dnsWatcher = w

	member := f.cookies[store.TeamRoleViewer]
	code, body := teamDo(t, f.rt, http.MethodGet, "/api/v1/domains/watch", "", withCookie(member))
	if code != http.StatusOK {
		t.Fatalf("list = %d %s", code, body)
	}
	var rows []dnsstatus.WatchEntry
	if err := json.Unmarshal([]byte(body), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Domain != "a.example.test" {
		t.Fatalf("member sees %+v, want only team A's domain", rows)
	}
	if code, _ = teamDo(t, f.rt, http.MethodGet, "/api/v1/domains/b.example.test/watch", "", withCookie(member)); code != http.StatusNotFound {
		t.Fatalf("other team's snapshot = %d, want 404", code)
	}
	if code, _ = teamDo(t, f.rt, http.MethodGet, "/api/v1/domains/a.example.test/watch", "", withCookie(member)); code != http.StatusOK {
		t.Fatalf("own snapshot = %d, want 200", code)
	}
}

func TestDomainsWatchFollowsTheCallersCurrentAccess(t *testing.T) {
	f := newTeamFixture(t)
	f.rt.dnsWatcher = newTestDNSWatcher(f)
	ctx := context.Background()
	data := openStreamData(t, f.rt, "/api/v1/domains/watch", f.cookies[store.TeamRoleViewer])
	attachTestPolicy(t, f.db, "deny-a-web", "Deny", AbilityRead, "app:"+appA, store.PrincipalTypeUser, f.members[store.TeamRoleViewer].ID)
	f.rt.dnsWatcher.Register(ctx, appA, "a.example.test")
	f.rt.dnsWatcher.Register(ctx, appA2, "a2.example.test")
	if got, ok := <-data; !ok || !strings.Contains(got, "a2.example.test") {
		t.Fatalf("first event = %q, open %v, want only the app still readable", got, ok)
	}
}

func TestDNSWatchNeedsAKnownOwner(t *testing.T) {
	f := newTeamFixture(t)
	f.rt.dnsWatcher = newTestDNSWatcher(f)
	ctx := context.Background()
	for app, domain := range map[string]string{"gone": "gone.example.test", standalone.Scope: "alone.example.test"} {
		f.rt.dnsWatcher.Register(ctx, app, domain)
	}
	_, dev := newDefaultTeamDeveloper(t, f)
	code, body := teamDo(t, f.rt, http.MethodGet, "/api/v1/domains/watch", "", withCookie(dev))
	if code != http.StatusOK || strings.Contains(body, "gone.example.test") || !strings.Contains(body, "alone.example.test") {
		t.Fatalf("list = %d %s, want only the standalone domain", code, body)
	}
}
