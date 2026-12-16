package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/dohub"
	"github.com/glincker/levelrail/internal/dohub/dohubtest"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const doTestToken = "dop_v1_writetoken" //nolint:gosec // a fake token for the local fake

func newDigitalOceanWriteRouter(t *testing.T) (*Router, *http.Cookie, *dohubtest.Fake) {
	t.Helper()
	f := dohubtest.New(doTestToken)
	t.Cleanup(f.Close)
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	mem := hetznerMemSecrets{dohub.SecretService + "/" + dohub.SecretKey: doTestToken}
	rt.digitalOceanHub = dohub.New(mem, secrets.ErrValueNotFound).WithBase(f.URL())
	return rt, cookie, f
}

const (
	doDroplet  = "/api/v1/digitalocean/droplets/7"
	doFirewall = "/api/v1/digitalocean/firewalls/bb4b2611-3d72-467b-8602-280330ecd65c/rules"
	doRecords  = "/api/v1/digitalocean/domains/example.test/records"
)

func TestDigitalOceanWritesDryRunChangesNothing(t *testing.T) {
	rt, cookie, f := newDigitalOceanWriteRouter(t)
	cases := []struct{ method, path, body, want string }{
		{http.MethodPost, doDroplet + "/actions/power_off", `{"dry_run":true}`, `"step_up":{"required":true`},
		{http.MethodPost, doDroplet + "/snapshot", `{"name":"snap","dry_run":true}`, `"name":"snap"`},
		{http.MethodPut, doDroplet + "/tags", `{"tags":["blue"],"dry_run":true}`, `"add":["blue"],"remove":["prod"]`},
		{http.MethodPut, doFirewall, `{"inbound_rules":[],"dry_run":true}`, `"step_up":{"required":true`},
		{http.MethodPost, doRecords, `{"type":"A","name":"api","data":"203.0.113.20","dry_run":true}`, `"dry_run":true`},
		{http.MethodPut, doRecords + "/3", `{"data":"203.0.113.30","dry_run":true}`, `"step_up":{"required":true`},
		{http.MethodDelete, doRecords + "/3", `{"dry_run":true}`, `"step_up":{"required":true`},
	}
	for _, c := range cases {
		rec := doPolicy(t, rt, cookie, c.method, c.path, c.body)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), c.want) || strings.Contains(rec.Body.String(), doTestToken) {
			t.Fatalf("%s %s: %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
	if f.Writes() != 0 || len(f.DropletTags()) != 1 || f.RecordCount() != 1 {
		t.Fatalf("a dry run wrote: %d writes", f.Writes())
	}
}

func TestDigitalOceanWritesCallTheFakeAndAudit(t *testing.T) {
	rt, cookie, f := newDigitalOceanWriteRouter(t)
	rec := doPolicy(t, rt, cookie, http.MethodPost, doDroplet+"/actions/reboot", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":"42"`) || strings.Contains(rec.Body.String(), doTestToken) {
		t.Fatalf("reboot %d: %s", rec.Code, rec.Body)
	}
	if rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/digitalocean/actions/42", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"completed"`) {
		t.Fatalf("poll %d: %s", rec.Code, rec.Body)
	}
	if rec = doPolicy(t, rt, cookie, http.MethodPost, doDroplet+"/snapshot", `{"name":"snap"}`); rec.Code != http.StatusOK {
		t.Fatalf("snapshot %d: %s", rec.Code, rec.Body)
	}
	if call, _ := f.Find(http.MethodPost, "/v2/droplets/7/actions"); call.Body != `{"type":"reboot"}` {
		t.Fatalf("reboot body %q", call.Body)
	}
	if rec = doPolicy(t, rt, cookie, http.MethodPut, doDroplet+"/tags", `{"tags":["prod","blue"]}`); rec.Code != http.StatusOK || len(f.DropletTags()) != 2 {
		t.Fatalf("tags %d: %s", rec.Code, rec.Body)
	}
	if rec = doPolicy(t, rt, cookie, http.MethodPut, doFirewall, `{"inbound_rules":[{"protocol":"tcp","ports":"22","sources":{"addresses":["0.0.0.0/0"]}},{"protocol":"tcp","ports":"443","sources":{"addresses":["0.0.0.0/0"]}}]}`); rec.Code != http.StatusOK {
		t.Fatalf("add rule (no removal, no step-up) %d: %s", rec.Code, rec.Body)
	}
	if rec = doPolicy(t, rt, cookie, http.MethodPost, doRecords, `{"type":"A","name":"api","data":"203.0.113.20","ttl":300}`); rec.Code != http.StatusOK || f.RecordCount() != 2 {
		t.Fatalf("create record %d: %s", rec.Code, rec.Body)
	}
	if rec = doPolicy(t, rt, cookie, http.MethodPut, doRecords+"/3", `{"ttl":600}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"www"`) {
		t.Fatalf("update record %d: %s", rec.Code, rec.Body)
	}
	entries, err := rt.auditLog.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if strings.HasPrefix(e.Action, "digitalocean.") {
			seen[e.Action] = true
			if strings.Contains(e.Detail, doTestToken) {
				t.Fatalf("token in audit detail")
			}
		}
	}
	for _, a := range []string{"digitalocean.droplet.reboot", "digitalocean.droplet.snapshot", "digitalocean.droplet.tags", "digitalocean.firewall.rules_set", "digitalocean.domain_record.create", "digitalocean.domain_record.update"} {
		if !seen[a] {
			t.Fatalf("no audit row for %s", a)
		}
	}
}

func TestDigitalOceanWritesNeedStepUpAndRoot(t *testing.T) {
	rt, cookie, f := newDigitalOceanWriteRouter(t)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, doDroplet + "/actions/power_off", ""},
		{http.MethodPost, doDroplet + "/actions/power_cycle", ""},
		{http.MethodPut, doDroplet + "/tags", `{"tags":[]}`},
		{http.MethodPut, doFirewall, `{"inbound_rules":[]}`},
		{http.MethodDelete, doRecords + "/3", ""},
		{http.MethodPut, doRecords + "/3", `{"data":"203.0.113.31"}`},
		{http.MethodPut, doRecords + "/3", `{"name":"mail"}`},
	} {
		rec := doPolicy(t, rt, cookie, c.method, c.path, c.body)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"step_up_required"`) {
			t.Fatalf("%s %s without step-up %d: %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
	if f.Writes() != 0 || f.RecordCount() != 1 {
		t.Fatalf("a refused write still reached the fake: %d", f.Writes())
	}

	agent := mintAgent(t, rt, "reader", []string{AbilityRead}, agentIdentity{})
	req := httptest.NewRequest(http.MethodPost, doDroplet+"/actions/reboot", nil)
	req.Header.Set("Authorization", "Bearer "+agent)
	rr := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden || f.Writes() != 0 {
		t.Fatalf("non-root %d writes %d", rr.Code, f.Writes())
	}
}
