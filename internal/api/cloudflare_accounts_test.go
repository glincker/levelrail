package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/cutover"
	"github.com/glincker/levelrail/internal/dnsrecords"
	"github.com/glincker/levelrail/internal/dnszones"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const (
	cfAcctOne   = "tok-api-acct-one"
	cfAcctTwo   = "tok-api-acct-two"
	acctZoneTwo = "ffffffffffffffffffffffffffffffff"
)

// twoAccountCF serves one zone per token and records which token asked for what.
type twoAccountCF struct {
	mu   sync.Mutex
	down string
	// calls holds "token path" for everything but the zone listing the account choice itself needs.
	calls []string
}

func (f *twoAccountCF) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	zone, ok := map[string][2]string{cfAcctOne: {testZone, "example.com"}, cfAcctTwo: {acctZoneTwo, "sub.example.com"}}[token]
	if !ok || (token == f.down && strings.HasPrefix(r.URL.Path, "/zones")) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	switch {
	case r.URL.Path == "/user/tokens/verify":
		_, _ = fmt.Fprint(w, `{"success":true,"result":{"id":"tid","status":"active"}}`)
	case r.URL.Path == "/zones":
		if n := r.URL.Query().Get("name"); n != "" && n != zone[1] {
			_, _ = fmt.Fprint(w, `{"success":true,"result":[]}`)
			return
		}
		_, _ = fmt.Fprintf(w, `{"success":true,"result":[{"id":%q,"name":%q,"status":"active"}]}`, zone[0], zone[1])
	case strings.HasPrefix(r.URL.Path, "/zones/"+zone[0]):
		f.calls = append(f.calls, token+" "+r.URL.Path)
		_, _ = fmt.Fprint(w, `{"success":true,"result":[]}`)
	default:
		f.calls = append(f.calls, token+" "+r.URL.Path)
		w.WriteHeader(http.StatusForbidden)
	}
}

func (f *twoAccountCF) take() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := strings.Join(f.calls, "\n")
	f.calls = nil
	return out
}

func newTwoAccountRouter(t *testing.T) (*Router, *store.DB, *twoAccountCF) {
	t.Helper()
	cf := &twoAccountCF{}
	srv := httptest.NewServer(cf)
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })
	rt, db := newTestRouter(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	in := &cloudflarehub.Inspector{BaseURL: srv.URL, HTTP: srv.Client(), Sleep: func(time.Duration) {}, Now: time.Now}
	// No zone lifetime, so every choice lists the zones again.
	rt.cloudflareHub = cloudflarehub.New(db, secrets.NewManager(db, mk), in).WithSecretNotFound(secrets.ErrValueNotFound)
	return rt, db, cf
}

func grantEverything(t *testing.T, rt *Router, db *store.DB) *http.Cookie {
	t.Helper()
	ctx := t.Context()
	if err := db.CreateUser(ctx, store.User{ID: "member", Email: "member@x.test", DisplayName: "member", Abilities: []string{AbilityRead, AbilityWrite, AbilityWriteSensitive}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateCloudflareGrant(ctx, store.CloudflareGrant{ID: "cfg_all", OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: "account",
		Actions: []string{store.CloudflareActionView, store.CloudflareActionDNSWrite, store.CloudflareActionTunnelsWrite, store.CloudflareActionEdgeWrite}, CreatedBy: "seed", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	return sessionCookieForTest(t, rt, "member")
}

func TestCloudflareAccountsRoutes(t *testing.T) {
	rt, db, _ := newTwoAccountRouter(t)
	root := loginTestSession(t, rt, db)
	member := grantEverything(t, rt, db)
	const path = "/api/v1/cloudflare/accounts"
	var bodies strings.Builder
	do := func(c *http.Cookie, method, p, body string, want int) string {
		t.Helper()
		rec := doPolicy(t, rt, c, method, p, body)
		bodies.WriteString(rec.Body.String())
		if rec.Code != want {
			t.Fatalf("%s %s %s = %d %s, want %d", method, p, body, rec.Code, rec.Body, want)
		}
		return rec.Body.String()
	}
	do(root, http.MethodPost, path, `{"token":"`+cfAcctOne+`"}`, http.StatusCreated)
	var second cloudflarehub.Account
	if err := json.Unmarshal([]byte(do(root, http.MethodPost, path, `{"name":"Client","token":"`+cfAcctTwo+`"}`, http.StatusCreated)), &second); err != nil || second.Primary || second.ID == "" {
		t.Fatalf("second account: %+v %v", second, err)
	}
	do(root, http.MethodPost, path, `{"name":"client","token":"`+cfAcctTwo+`"}`, http.StatusConflict)
	do(root, http.MethodPost, path, `{"name":"Other","token":"tok-unknown"}`, http.StatusBadRequest)
	do(root, http.MethodPatch, path+"/"+second.ID, `{"name":" "}`, http.StatusBadRequest)
	do(root, http.MethodPatch, path+"/cfa_none", `{"name":"X"}`, http.StatusNotFound)
	if out := do(root, http.MethodPatch, path+"/"+second.ID, `{"name":"Agency"}`, http.StatusOK); !strings.Contains(out, `"Agency"`) {
		t.Fatalf("rename answer: %s", out)
	}
	for _, c := range []struct{ method, p, body string }{
		{http.MethodGet, path, ""}, {http.MethodPost, path, `{"token":"` + cfAcctTwo + `"}`},
		{http.MethodPatch, path + "/" + second.ID, `{"name":"Mine"}`}, {http.MethodDelete, path + "/" + second.ID, ""},
	} {
		do(member, c.method, c.p, c.body, http.StatusForbidden)
	}
	do(root, http.MethodDelete, path+"/"+second.ID, "", http.StatusNoContent)
	do(root, http.MethodDelete, path+"/"+second.ID, "", http.StatusNotFound)
	if out := do(root, http.MethodGet, path, "", http.StatusOK); strings.Contains(out, "Agency") || !strings.Contains(out, `"primary":true`) {
		t.Fatalf("list after remove: %s", out)
	}
	entries, err := db.ListAuditEntries(t.Context(), 200, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]bool{}
	for _, e := range entries {
		actions[e.Action] = true
		bodies.WriteString(e.Detail + e.Path)
	}
	for _, a := range []string{"cloudflare.account.add", "cloudflare.account.rename", "cloudflare.account.remove"} {
		if !actions[a] {
			t.Errorf("no audit entry %s", a)
		}
	}
	if strings.Contains(bodies.String(), "tok-api-acct") {
		t.Error("a token reached an answer or the audit log")
	}
}

func TestCloudflareGrantNeverReachesAnAddedAccount(t *testing.T) {
	rt, db, cf := newTwoAccountRouter(t)
	root := loginTestSession(t, rt, db)
	member := grantEverything(t, rt, db)
	rt.cloudflareTunnelSecrets = newFakeCloudflareTunnelSecrets()
	ctx := t.Context()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1"}); err != nil {
		t.Fatal(err)
	}
	for _, tok := range []string{cfAcctOne, cfAcctTwo} {
		if rec := doPolicy(t, rt, root, http.MethodPost, "/api/v1/cloudflare/accounts", `{"token":"`+tok+`"}`); rec.Code != http.StatusCreated {
			t.Fatalf("add = %d %s", rec.Code, rec.Body)
		}
	}
	cf.take()
	calls := []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/domains/attach", `{"hostname":"app.sub.example.com","app_id":"web","target":"custom","custom_target":"203.0.113.7","dry_run":true}`},
		{http.MethodPost, "/api/v1/domains/publish", `{"hostname":"app.sub.example.com","app_id":"web","dry_run":true}`},
		{http.MethodGet, "/api/v1/cloudflare/zones/" + acctZoneTwo + "/dns", ""},
		{http.MethodPost, "/api/v1/cloudflare/zones/" + acctZoneTwo + "/dns", `{"type":"A","name":"x","content":"203.0.113.7"}`},
		{http.MethodPut, "/api/v1/cloudflare/zones/" + acctZoneTwo + "/ssl-mode", `{"mode":"strict"}`},
		{http.MethodGet, "/api/v1/dns/zones/" + acctZoneTwo + "/records", ""},
	}
	for _, c := range calls {
		rec := doPolicy(t, rt, member, c.method, c.path, c.body)
		if got := cf.take(); strings.Contains(got, cfAcctTwo) {
			t.Errorf("%s %s used the added account: %s (%d %s)", c.method, c.path, got, rec.Code, rec.Body)
		}
	}
	rec := doPolicy(t, rt, root, calls[0].method, calls[0].path, calls[0].body)
	if got := cf.take(); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), acctZoneTwo) || !strings.Contains(got, cfAcctTwo) || strings.Contains(got, cfAcctOne) {
		t.Fatalf("root attach = %d %s, calls %q", rec.Code, rec.Body, got)
	}

	asMember := withCloudflareCaller(ctx, func() bool { return false })
	if tok, err := rt.hubDNSTokenForDomain(asMember, "app.sub.example.com"); tok != "" || !errors.Is(err, dnsrecords.ErrZoneNotFound) {
		t.Fatalf("member token for the added account: got one = %v, err %v", tok != "", err)
	}
	if tok, err := rt.hubDNSTokenForDomain(asMember, "www.example.com"); err != nil || tok != cfAcctOne {
		t.Fatalf("member lost the primary account: %v", err)
	}
	if _, err := rt.cloudflareAccountFor(asMember, "no_such_feature", "app.sub.example.com"); !errors.Is(err, cloudflarehub.ErrNoAccountForZone) {
		t.Fatalf("member learned that an added account without a usable token holds the zone: %v", err)
	}

	runs := cutover.DBStore{DB: db}
	for id, root := range map[string]bool{"cut_member": false, "cut_root": true} {
		if err := runs.Create(ctx, cutover.Run{ID: id, App: id, Mode: cutover.ModeDryRun, State: cutover.StatePlanning, DNSWrite: root, CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		tok, err := rt.hubDNSTokenForDomain(cutoverRunContext(&cutover.Runner{Store: runs}, id), "app.sub.example.com")
		if (tok == cfAcctTwo) != root || (err == nil) != root {
			t.Fatalf("%s: reached the added account = %v, err %v", id, tok != "", err)
		}
	}

	names := func(ctx context.Context) string {
		zones, err := rt.hubZoneProvider(ctx).ListZones(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := ""
		for _, z := range zones {
			out += z.Name + " "
		}
		return out
	}
	if got := names(asMember); got != "example.com " {
		t.Fatalf("member zones %q", got)
	}
	if got := names(ctx); got != "example.com sub.example.com " {
		t.Fatalf("server zones %q", got)
	}
}

func TestCloudflareZoneLookupNeverFallsBackToPrimary(t *testing.T) {
	rt, db, cf := newTwoAccountRouter(t)
	root := loginTestSession(t, rt, db)
	ctx := t.Context()
	for _, tok := range []string{cfAcctOne, cfAcctTwo} {
		if rec := doPolicy(t, rt, root, http.MethodPost, "/api/v1/cloudflare/accounts", `{"token":"`+tok+`"}`); rec.Code != http.StatusCreated {
			t.Fatalf("add = %d %s", rec.Code, rec.Body)
		}
	}
	if tok, err := rt.hubDNSTokenForDomain(ctx, "nobody.org"); tok != "" || !errors.Is(err, dnsrecords.ErrZoneNotFound) {
		t.Fatalf("no zone: got a token = %v, err %v", tok != "", err)
	}
	p := rt.hubZoneProvider(ctx)
	if _, err := p.ListRecordSets(ctx, dnszones.Zone{ID: acctZoneTwo, Name: "sub.example.com"}); err != nil {
		t.Fatal(err)
	}
	if got := cf.take(); !strings.Contains(got, cfAcctTwo+" /zones/"+acctZoneTwo) || strings.Contains(got, cfAcctOne+" /zones/"+acctZoneTwo) {
		t.Fatalf("records were read with the wrong account: %q", got)
	}
	cf.mu.Lock()
	cf.down = cfAcctTwo
	cf.mu.Unlock()
	// example.com matches, but the account that did not answer may hold a closer zone.
	if tok, err := rt.hubDNSTokenForDomain(ctx, "app.sub.example.com"); tok != "" || err == nil || errors.Is(err, dnsrecords.ErrZoneNotFound) {
		t.Fatalf("failed lookup: got a token = %v, err %v", tok != "", err)
	}
	cf.take()
	rec := doPolicy(t, rt, root, http.MethodPost, "/api/v1/domains/attach", `{"hostname":"app.sub.example.com","app_id":"web","target":"custom","custom_target":"203.0.113.7","dry_run":true}`)
	if got := cf.take(); rec.Code < http.StatusBadRequest || got != "" {
		t.Fatalf("attach after a failed lookup = %d %s, calls %q", rec.Code, rec.Body, got)
	}
}

func TestUnpublishUsesTheAccountThatMadeTheRoute(t *testing.T) {
	rt, db, _ := newTwoAccountRouter(t)
	root := loginTestSession(t, rt, db)
	var second cloudflarehub.Account
	for _, tok := range []string{cfAcctOne, cfAcctTwo} {
		rec := doPolicy(t, rt, root, http.MethodPost, "/api/v1/cloudflare/accounts", `{"token":"`+tok+`"}`)
		if err := json.Unmarshal(rec.Body.Bytes(), &second); err != nil || rec.Code != http.StatusCreated {
			t.Fatalf("add = %d %s", rec.Code, rec.Body)
		}
	}
	// The fake refuses tunnel permissions, so the stored checks are widened by hand.
	for id, account := range map[string]string{store.CloudflarePrimaryAccountID: "acct-one", second.ID: "acct-two"} {
		row, err := db.GetCloudflareAccount(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		row.AccountID = account
		row.LastCheck = `{"valid":true,"account_id":"` + account + `","features":[{"feature":"` + cloudflarehub.FeatureTunnels + `","enabled":true}]}`
		if err := db.SaveCloudflareAccount(t.Context(), *row); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, account, want string
		root                bool
	}{
		{"added account", second.ID, "acct-two", true},
		{"row from before accounts", "", "acct-one", true},
		{"removed account", "cfa_gone", "", true},
		{"member", second.ID, "", false},
	} {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r = r.WithContext(withCloudflareCaller(r.Context(), func() bool { return tc.root }))
		w := httptest.NewRecorder()
		client, ok := rt.cloudflareTunnelClientByID(w, r, tc.account)
		if ok != (tc.want != "") || (ok && client.AccountID != tc.want) || (!ok && w.Code != http.StatusConflict) {
			t.Errorf("%s: ok = %v, answer %d %s", tc.name, ok, w.Code, w.Body)
		}
	}
}
