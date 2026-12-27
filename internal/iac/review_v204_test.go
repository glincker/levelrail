package iac

import (
	"strings"
	"testing"
)

func TestPlanHashCoversCutValues(t *testing.T) {
	long := strings.Repeat("a", PlanValueMax()+10)
	hash := func(old, val string) string {
		fields, _ := diffFields(map[string]any{"messageTemplate": val}, map[string]any{"messageTemplate": old}, nil, false)
		return planHashV2("git", false, []Change{{Kind: KindNotificationChannel, Name: "ops", Action: ActionUpdate, Fields: fields}}, nil)
	}
	base := hash(long+"1", long+"2")
	if hash(long+"1", long+"3") == base {
		t.Error("desired values that differ past the cut share a hash")
	}
	if hash(long+"4", long+"2") == base {
		t.Error("live values that differ past the cut share a hash")
	}
	if hash(long+"1", long+"2") != base {
		t.Error("the same plan hashed differently")
	}
}

func TestLedgerGateCoversInstanceResourceKinds(t *testing.T) {
	for _, kind := range []Kind{KindNotificationChannel, KindBackupTarget, KindDNSZone} {
		st := &State{
			channelList:   map[string]wireChannel{"ops": {}},
			backupTargets: map[string]wireBackupTarget{"ops": {}},
			zones:         map[string][]*liveZone{"ops": {{}}},
		}
		r := &Resource{Kind: kind, Name: "ops"}
		st.ledger = NewLedger("s2", "other", "", nil)
		p := &planner{st: st}
		plan := map[Kind]func(*Resource){KindNotificationChannel: p.planNotificationChannel,
			KindBackupTarget: p.planBackupTarget, KindDNSZone: p.planDNSZone}[kind]
		plan(r)
		if len(p.items) != 1 || len(LedgerConflicts(Plan{Changes: []Change{p.items[0].Change}})) != 1 {
			t.Errorf("%s: an existing unowned resource was not refused", kind)
		}
		st.ledger.Adopt = true
		if p.ledgerGate(r) {
			t.Errorf("%s: adopt did not allow the claim", kind)
		}
	}
}

func TestDNSZonePlanHashCoversRecordsAndAccount(t *testing.T) {
	f := newFake()
	f.route("GET", `/api/v1/dns/zones`, func(_ []string, _ map[string]any) (any, error) {
		return map[string]any{"zones": []map[string]any{}}, nil
	})
	doc := func(provider, account, value string) string {
		return "version: 1\nkind: DNSZone\nmetadata: {name: example.com}\nspec:\n  provider: " + provider +
			"\n  accountId: " + account + "\n  records:\n    - {name: s._domainkey, type: TXT, values: [" + value + "]}\n"
	}
	long := strings.Repeat("a", PlanValueMax()+10)
	hash := func(provider, account, value string) string {
		return planFor(t, f, doc(provider, account, value), Options{Source: "git"}).Hash
	}
	base := hash("cloudflare", "one", long+"1")
	if hash("cloudflare", "one", long+"1") != base {
		t.Error("the same plan hashed differently")
	}
	for name, got := range map[string]string{
		"record past the cut": hash("cloudflare", "one", long+"2"),
		"account":             hash("cloudflare", "two", long+"1"),
		"provider":            hash("route53", "one", long+"1"),
	} {
		if got == base {
			t.Errorf("%s: hash did not change", name)
		}
	}
}

func TestPipelinePlanHashCoversWholeYAML(t *testing.T) {
	hash := func(live, want string) string {
		st := &State{
			apps:      map[string]*liveApp{"web": {}},
			pipelines: map[string]map[string]wirePipeline{"web": {"ci": {Name: "ci", YAML: live, Enabled: true}}},
		}
		p := &planner{st: st}
		p.planPipeline(&Resource{Kind: KindPipeline, Name: "ci", Scope: "web", Fields: map[string]any{"yaml": want, "enabled": true}})
		return planHashV2("git", false, []Change{p.items[0].Change}, nil)
	}
	base := hash("name: ci\nold: 1", "name: ci\nnew: 1")
	if hash("name: ci\nold: 1", "name: ci\nnew: 2") == base {
		t.Error("desired yaml past the first line is not hashed")
	}
	if hash("name: ci\nold: 2", "name: ci\nnew: 1") == base {
		t.Error("live yaml is not hashed")
	}
}
