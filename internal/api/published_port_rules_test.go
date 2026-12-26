package api

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestDeleteApp_FirewallRulesClosedAndRestored(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	pin, shared := 24100, 24300
	for _, s := range []store.DesiredService{
		{Name: "web", Image: "i:1", Port: 80, HostPort: &pin, BindAddress: "public"},
		{Name: "web-2", Image: "i:1", Port: 80},
		{Name: "needs", Image: "i:1", Port: 80, HostPort: &shared, BindAddress: "public"},
	} {
		if err := db.SaveDesiredService(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	for id, r := range map[string]store.FirewallRule{
		"r1": {Port: pin, Label: "app-exposure:web"},
		"r2": {Port: 24200, Label: "published-port:web:24200/tcp"},
		"r3": {Port: shared, Label: "published-port:web:24300/tcp"},
		"r4": {Port: 24400, Label: "app-exposure:web-2"},
		"r5": {Port: 24500, Label: "published-port:web-2:24500/tcp"},
	} {
		r.ID, r.Protocol, r.Action, r.CreatedAt = id, "tcp", store.FirewallRuleActionAllow, "2026-01-01T00:00:00Z"
		if err := db.SaveFirewallRule(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	labels := func() []string {
		rules, err := db.ListFirewallRules(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range rules {
			out = append(out, r.Label)
		}
		slices.Sort(out)
		return out
	}
	before := labels()
	if got := secretsDo(t, rt, cookie, http.MethodDelete, "/api/v1/apps/web", ""); got != http.StatusNoContent {
		t.Fatalf("delete = %d", got)
	}
	// 24300 stays: "needs" is published on it and has no rule of its own.
	want := []string{"app-exposure:web-2", "published-port:web-2:24500/tcp", "published-port:web:24300/tcp"}
	if got := labels(); !slices.Equal(got, want) {
		t.Fatalf("after delete %v, want %v", got, want)
	}
	if got := secretsDo(t, rt, cookie, http.MethodPost, "/api/v1/recently-deleted/app/web/restore", `{"confirm":"web"}`); got != http.StatusOK {
		t.Fatalf("restore = %d", got)
	}
	if got := labels(); !slices.Equal(got, before) {
		t.Fatalf("after restore %v, want %v", got, before)
	}
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil || len(svc.Labels) != 0 {
		t.Fatalf("restored %+v, %v", svc, err)
	}
}

// Labels are the app owner's to write, so nothing in them may open a port on a restore.
func TestRestoreDeletedApp_LabelsOpenNoPorts(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	forged := `[{"Port":24600,"Protocol":"tcp","Action":"allow","Label":"app-exposure:web"}]`
	labels := map[string]string{"undo-firewall-rules": forged, "undo": forged, "firewall_rules": forged}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "i:1", Port: 80, Labels: labels}); err != nil {
		t.Fatal(err)
	}
	if got := secretsDo(t, rt, cookie, http.MethodDelete, "/api/v1/apps/web", ""); got != http.StatusNoContent {
		t.Fatalf("delete = %d", got)
	}
	if got := secretsDo(t, rt, cookie, http.MethodPost, "/api/v1/recently-deleted/app/web/restore", `{"confirm":"web"}`); got != http.StatusOK {
		t.Fatalf("restore = %d", got)
	}
	if rules, err := db.ListFirewallRules(ctx); err != nil || len(rules) != 0 {
		t.Fatalf("rules after restore = %+v, %v, want none", rules, err)
	}
}

func TestRestoreAppFirewallRules_OnlySafeRulesComeBack(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.firewallRequiredPorts = []int{9443}
	ctx := context.Background()
	const label = "app-exposure:web"
	rt.restoreAppFirewallRules(ctx, "web", []store.FirewallRule{
		{Port: 24700, Protocol: "tcp", Action: store.FirewallRuleActionAllow, Label: label},
		{Port: 24701, Protocol: "tcp", Action: "deny", Label: label},
		{Port: 24702, Protocol: "tcp", Action: store.FirewallRuleActionAllow, NodeID: "n1", Label: label},
		{Port: 9443, Protocol: "tcp", Action: store.FirewallRuleActionAllow, SourceCIDR: "10.0.0.0/8", Label: label},
		{Port: 24703, Protocol: "tcp", Action: store.FirewallRuleActionAllow, Label: "app-exposure:other"},
	})
	rules, err := db.ListFirewallRules(ctx)
	if err != nil || len(rules) != 1 || rules[0].Port != 24700 {
		t.Fatalf("rules = %+v, %v, want only 24700", rules, err)
	}
}
