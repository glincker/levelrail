package dohub

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/dohub/dohubtest"
)

func fakeClient(t *testing.T) (*Client, *dohubtest.Fake) {
	t.Helper()
	f := dohubtest.New(testToken)
	t.Cleanup(f.Close)
	return NewClient(testToken).WithBase(f.URL()), f
}

func TestWritesSendTheRightBodiesToTheFake(t *testing.T) {
	c, f := fakeClient(t)
	ctx := context.Background()

	act, err := c.DropletAction(ctx, dohubtest.DropletID, ActionReboot)
	if err != nil || act.ID != dohubtest.ActionID || act.Type != ActionReboot || act.ResourceID != dohubtest.DropletID {
		t.Fatalf("action %+v %v", act, err)
	}
	if call, _ := f.Find(http.MethodPost, "/v2/droplets/7/actions"); call.Body != `{"type":"reboot"}` {
		t.Fatalf("action body %q", call.Body)
	}
	if got, err := c.GetAction(ctx, dohubtest.ActionID); err != nil || got.Status != "completed" || got.Completed == "" {
		t.Fatalf("poll %+v %v", got, err)
	}
	if _, err := c.SnapshotDroplet(ctx, dohubtest.DropletID, " before-upgrade "); err != nil {
		t.Fatal(err)
	}
	if calls := f.Calls(); !strings.Contains(calls[len(calls)-1].Body, `"name":"before-upgrade","type":"snapshot"`) {
		t.Fatalf("snapshot body %q", calls[len(calls)-1].Body)
	}

	if err := c.ApplyDropletTags(ctx, dohubtest.DropletID, []string{"blue"}, []string{"prod"}); err != nil {
		t.Fatal(err)
	}
	if tags := f.DropletTags(); !slices.Equal(tags, []string{"blue"}) {
		t.Fatalf("tags %v", tags)
	}

	fw, err := c.GetFirewall(ctx, dohubtest.FirewallID)
	if err != nil || len(fw.InboundRules) != 1 {
		t.Fatalf("firewall %+v %v", fw, err)
	}
	if _, err := c.SetFirewallRules(ctx, fw, nil, fw.OutboundRules); err != nil {
		t.Fatal(err)
	}
	call, _ := f.Find(http.MethodPut, "/v2/firewalls/"+dohubtest.FirewallID)
	for _, want := range []string{`"name":"fw"`, `"droplet_ids":[7]`, `"tags":["edge"]`, `"inbound_rules":[]`} {
		if !strings.Contains(call.Body, want) {
			t.Fatalf("firewall put %q lacks %s", call.Body, want)
		}
	}

	rec, err := c.CreateRecord(ctx, dohubtest.Domain, Record{Type: "A", Name: "api", Data: "203.0.113.20", TTL: 300})
	if err != nil || rec.ID == "" || f.RecordCount() != 2 {
		t.Fatalf("create %+v %v", rec, err)
	}
	if _, err := c.UpdateRecord(ctx, dohubtest.Domain, rec.ID, Record{Type: "A", Name: "api", Data: "203.0.113.21"}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteRecord(ctx, dohubtest.Domain, rec.ID); err != nil || f.RecordCount() != 1 {
		t.Fatalf("delete %v", err)
	}
}

func TestWriteValidationRefusesBeforeAnyCall(t *testing.T) {
	c, f := fakeClient(t)
	ctx := context.Background()
	if _, err := c.DropletAction(ctx, "7/../8", ActionReboot); err == nil {
		t.Fatal("path id accepted")
	}
	if _, err := c.DropletAction(ctx, "7", "destroy"); err == nil {
		t.Fatal("unknown action accepted")
	}
	if _, err := NormalizeTags([]string{"ok-tag", "bad tag"}); err == nil {
		t.Fatal("tag with space accepted")
	}
	for _, r := range []Record{{Type: "A", Name: "x", Data: "::1"}, {Type: "MX", Name: "@", Data: "mail.example.test."}, {Type: "SOA", Name: "@", Data: "x"}, {Type: "A", Name: "x", Data: "1.2.3.4", TTL: 5}} {
		if _, err := c.CreateRecord(ctx, dohubtest.Domain, r); err == nil {
			t.Fatalf("record %+v accepted", r)
		}
	}
	bad := []FirewallRule{{Protocol: "tcp", Sources: &RuleTarget{Addresses: []string{"0.0.0.0/0"}}}}
	if ValidateRules(bad, true) == nil || ValidateRules([]FirewallRule{{Protocol: "icmp", Destinations: &RuleTarget{Addresses: []string{"1.2.3.4"}}}}, true) == nil {
		t.Fatal("bad rules accepted")
	}
	if f.Writes() != 0 {
		t.Fatalf("a refused request still wrote %d times", f.Writes())
	}
}

func TestApplyDropletTagsMarksOnlyRealPartialFailures(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	c := NewClient(testToken).WithBase(srv.URL)
	ctx := context.Background()

	err := c.ApplyDropletTags(ctx, dohubtest.DropletID, []string{"blue"}, []string{"prod"})
	if !errors.Is(err, ErrPartialTags) || !errors.Is(err, ErrForbidden) {
		t.Fatalf("add landed then remove failed: %v", err)
	}
	err = c.ApplyDropletTags(ctx, dohubtest.DropletID, nil, []string{"prod"})
	if err == nil || errors.Is(err, ErrPartialTags) {
		t.Fatalf("first call failed, nothing changed: %v", err)
	}
	if add, remove := DiffTags([]string{"prod"}, []string{"Prod", "blue"}); !slices.Equal(add, []string{"blue"}) || len(remove) != 0 {
		t.Fatalf("case only rename diff add=%v remove=%v", add, remove)
	}
}
