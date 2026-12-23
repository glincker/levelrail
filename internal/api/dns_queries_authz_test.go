package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/network"
	"github.com/glincker/levelrail/internal/store"
)

// dnsSeen lists the apps one DNS route returned, "" standing for unattributed lookups.
func dnsSeen(t *testing.T, rt *Router, cookie *http.Cookie, path string) map[string]bool {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, path, ""))
	got := map[string]bool{}
	// A refused route shows nothing, which is also a pass for a denied caller.
	if rec.Code == http.StatusForbidden {
		return got
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: status %d %s", path, rec.Code, rec.Body.String())
	}
	var body struct {
		Queries []network.QueryRecord    `json:"queries"`
		Apps    []network.AppDNSCounters `json:"apps"`
		Total   network.AppDNSCounters   `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, q := range body.Queries {
		got[q.App] = true
	}
	var sum uint64
	for _, c := range body.Apps {
		if c.App == "unknown" {
			got[""] = true
		} else {
			got[c.App] = true
		}
		sum += c.Queries
	}
	if body.Total.Queries != sum {
		t.Fatalf("%s: total %d is not the sum %d of the visible apps", path, body.Total.Queries, sum)
	}
	return got
}

func TestDNSQueriesThroughRealAuthz(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	// An app outside every team, so a plain reader has something it may see.
	const appC = "c-web"
	if err := f.db.SaveDesiredService(ctx, store.DesiredService{Name: appC, Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	ipA, ipB, ipC, ipX := netip.MustParseAddr("10.9.0.1"), netip.MustParseAddr("10.9.0.2"), netip.MustParseAddr("10.9.0.4"), netip.MustParseAddr("10.9.0.3")
	log := network.NewQueryLog(network.QueryLogConfig{
		Enabled: func() bool { return true },
		Size:    func() int { return 100 },
		Privacy: func() string { return network.QueryPrivacyNamesOnly },
		AppForIP: func(ip netip.Addr) string {
			return map[netip.Addr]string{ipA: appA, ipB: appB, ipC: appC}[ip]
		},
	})
	now := time.Now()
	for _, ip := range []netip.Addr{ipA, ipB, ipC, ipX} {
		log.Observe(ip, "db.internal", "A", "NOERROR", "mesh", 1, time.Millisecond, now)
	}
	f.rt.SetDNSQueryLog(log)

	root := storeUserWithAbilitiesForTest(t, f.db, "root@dnsq.test", []string{AbilityRoot})
	denied := storeUserWithAbilitiesForTest(t, f.db, "denied@dnsq.test", []string{AbilityRead})
	if err := f.db.SavePolicy(ctx, store.Policy{ID: "pol_dnsq_deny", Name: "deny", Document: `{"Statement":[{"Effect":"Deny","Action":["read"],"Resource":["project:` + projA + `"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.AttachPolicy(ctx, "att_dnsq", "pol_dnsq_deny", store.PrincipalTypeUser, denied.ID); err != nil {
		t.Fatal(err)
	}
	restricted := storeUserWithAbilitiesForTest(t, f.db, "restricted@dnsq.test", []string{AbilityRead})
	if err := f.db.CreateRole(ctx, store.Role{ID: "role_dnsq_vis", Name: "vis", Abilities: []string{AbilityRead}, Visibility: store.RoleVisibilityGranted}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetUserRole(ctx, restricted.ID, "role_dnsq_vis"); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetUserEnvironmentGrants(ctx, restricted.ID, []string{envA}); err != nil {
		t.Fatal(err)
	}

	type want struct{ a, b, c, unattributed bool }
	cases := []struct {
		name   string
		cookie *http.Cookie
		want   want
	}{
		{"root", sessionCookieForTest(t, f.rt, root.ID), want{true, true, true, true}},
		{"project denied", sessionCookieForTest(t, f.rt, denied.ID), want{c: true}},
		{"restricted role", sessionCookieForTest(t, f.rt, restricted.ID), want{}},
		{"team developer", f.cookies[store.TeamRoleDeveloper], want{}},
	}
	for _, c := range cases {
		for _, path := range []string{"/api/v1/dns/queries", "/api/v1/dns/stats"} {
			got := dnsSeen(t, f.rt, c.cookie, path)
			if have := (want{got[appA], got[appB], got[appC], got[""]}); have != c.want {
				t.Errorf("%s %s: saw %+v, want %+v", c.name, path, have, c.want)
			}
		}
	}
}
