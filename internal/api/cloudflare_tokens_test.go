package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	tokensHubID    = "hub-token-id"             //nolint:gosec // fake fixture
	tokensSecret   = "minted-secret-value-9f3a" //nolint:gosec // fake fixture, not a credential
	tokensZoneID   = "0123456789abcdef0123456789abcdef"
	tokensBasePath = "/api/v1/cloudflare/tokens" //nolint:gosec // route path
)

// tokensFake plays Cloudflare's token API for a user token and counts the writes that reach it.
type tokensFake struct {
	mints, deletes atomic.Int32
	empty          bool
}

func (f *tokensFake) install(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok := func(result string) { _, _ = fmt.Fprintf(w, `{"success":true,"result":%s}`, result) }
		p := r.URL.Path
		switch {
		case r.Method == http.MethodGet && p == "/user/tokens/verify":
			ok(`{"id":"` + tokensHubID + `","status":"active"}`)
		case r.Method == http.MethodGet && p == "/zones":
			ok(`[{"id":"` + tokensZoneID + `","name":"example.com"}]`)
		case r.Method == http.MethodGet && p == "/user/tokens/permission_groups":
			ok(`[{"id":"pg-tok","name":"API Tokens Write","scopes":["com.cloudflare.api.account"]},{"id":"pg-zone","name":"Zone Read","scopes":["com.cloudflare.api.account.zone"]},{"id":"pg-acct","name":"Account Settings Read","scopes":["com.cloudflare.api.account"]}]`)
		case r.Method == http.MethodGet && p == "/user/tokens/"+tokensHubID:
			ok(`{"id":"` + tokensHubID + `","name":"hub","status":"active","policies":[{"effect":"allow","permission_groups":[{"id":"pg-zone","name":"Zone Read"}],"resources":{"com.cloudflare.api.account.acc1":"*"}}]}`)
		case r.Method == http.MethodGet && p == "/user/tokens":
			if f.empty {
				ok(`[]`)
				return
			}
			ok(`[{"id":"` + tokensHubID + `","name":"hub","status":"active"},{"id":"t2","name":"levelrail-ci","status":"active","expires_on":"2027-01-01T00:00:00Z"},{"id":"t3","name":"by-hand","status":"active"}]`)
		case r.Method == http.MethodPost && p == "/user/tokens":
			f.mints.Add(1)
			ok(`{"id":"new-id","name":"x","value":"` + tokensSecret + `"}`)
		case r.Method == http.MethodDelete && strings.HasPrefix(p, "/user/tokens/"):
			f.deletes.Add(1)
			ok(`{"id":"gone"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, `{"success":false,"errors":[{"code":7003,"message":"not found"}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })
}

func tokensSetup(t *testing.T) (*tokensFake, *Router, *http.Cookie, *store.DB) {
	t.Helper()
	f := &tokensFake{}
	f.install(t)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	return f, rt, loginTestSession(t, rt, db), db
}

func TestCloudflareTokenRoutesRefuseNonRoot(t *testing.T) {
	_, rt, _, db := tokensSetup(t)
	const plain = "read-only-token-for-cf-tokens" //nolint:gosec // fake fixture, not a credential
	if err := db.SaveAPIToken(t.Context(), store.APIToken{ID: "tok_cf_read", Name: "viewer", TokenHash: hashToken(plain), Abilities: []string{AbilityRead}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	routes := []struct{ method, path, body string }{
		{http.MethodGet, tokensBasePath, ""},
		{http.MethodPost, tokensBasePath, `{"name":"a","permission_groups":["Zone Read"],"resources":["account"],"dry_run":true}`},
		{http.MethodDelete, tokensBasePath + "/t2", ""},
		{http.MethodGet, "/api/v1/cloudflare/registrar/domains", ""},
		{http.MethodPut, "/api/v1/cloudflare/registrar/domains/example.com", `{"locked":false,"dry_run":true}`},
	}
	for _, c := range routes {
		req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		req.Header.Set("Authorization", "Bearer "+plain)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s = %d, want 403", c.method, c.path, rec.Code)
		}
	}
}

func TestCloudflareTokenListShapeAndEmptyArrays(t *testing.T) {
	f, rt, cookie, _ := tokensSetup(t)
	rec := doPolicy(t, rt, cookie, http.MethodGet, tokensBasePath, "")
	var out struct {
		Hub struct {
			ID       string `json:"id"`
			Policies []struct {
				Groups    []string `json:"permission_groups"`
				Resources []string `json:"resources"`
			} `json:"policies"`
		} `json:"hub_token"`
		Tokens []struct {
			ID     string `json:"id"`
			Issued bool   `json:"issued_by_levelrail"`
		} `json:"tokens"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK || out.Hub.ID != tokensHubID || len(out.Tokens) != 3 || len(out.Hub.Policies) != 1 {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	if !out.Tokens[1].Issued || out.Tokens[2].Issued {
		t.Fatalf("issued flags wrong: %s", rec.Body)
	}
	f.empty = true
	cloudflareHubLayer.reset() // the upstream changed under the read cache
	rec = doPolicy(t, rt, cookie, http.MethodGet, tokensBasePath, "")
	if !strings.Contains(rec.Body.String(), `"tokens":[]`) {
		t.Fatalf("empty list must be an array: %s", rec.Body)
	}
}

func TestCloudflareTokenDeleteHubTokenIsRefused(t *testing.T) {
	f, rt, cookie, _ := tokensSetup(t)
	grantStepUp(t, rt, cookie)
	rec := doPolicy(t, rt, cookie, http.MethodDelete, tokensBasePath+"/"+tokensHubID, "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "hub_token_in_use") || f.deletes.Load() != 0 {
		t.Fatalf("hub token delete = %d %s", rec.Code, rec.Body)
	}
}

func TestCloudflareTokenRevokeNeedsStepUp(t *testing.T) {
	f, rt, cookie, db := tokensSetup(t)
	rec := doPolicy(t, rt, cookie, http.MethodDelete, tokensBasePath+"/t2", "")
	if rec.Code != http.StatusForbidden || f.deletes.Load() != 0 {
		t.Fatalf("revoke without step-up = %d %s", rec.Code, rec.Body)
	}
	grantStepUp(t, rt, cookie)
	rec = doPolicy(t, rt, cookie, http.MethodDelete, tokensBasePath+"/t2", "")
	if rec.Code != http.StatusOK || f.deletes.Load() != 1 || !auditHasAction(t, db, "cloudflare.token.revoke") {
		t.Fatalf("revoke = %d %s", rec.Code, rec.Body)
	}
}

func TestCloudflareTokenInvalidInputsAreRefused(t *testing.T) {
	f, rt, cookie, _ := tokensSetup(t)
	cases := map[string]struct{ body, code string }{
		"scheme":   {`{"name":"a","permission_groups":["Zone Read"],"resources":["https://x"],"dry_run":true}`, "invalid_resource"},
		"badzone":  {`{"name":"a","permission_groups":["Zone Read"],"resources":["zone/nope"],"dry_run":true}`, "invalid_resource"},
		"none":     {`{"name":"a","permission_groups":["Zone Read"],"resources":[],"dry_run":true}`, "invalid_resource"},
		"ttl":      {`{"name":"a","permission_groups":["Zone Read"],"resources":["account"],"ttl_days":100000,"dry_run":true}`, "invalid_ttl"},
		"group":    {`{"name":"a","permission_groups":["Nope"],"resources":["account"],"dry_run":true}`, "invalid_permission_group"},
		"tokgroup": {`{"name":"a","permission_groups":["API Tokens Write"],"resources":["account"],"dry_run":true}`, "forbidden_group"},
		"unkzone":  {`{"name":"a","permission_groups":["Zone Read"],"resources":["zone/ffffffffffffffffffffffffffffffff"],"dry_run":true}`, "invalid_resource"},
		"noname":   {`{"name":" ","permission_groups":["Zone Read"],"resources":["account"],"dry_run":true}`, "invalid_name"},
		"mismatch": {`{"name":"a","permission_groups":["Account Settings Read"],"resources":["zone/` + tokensZoneID + `"]}`, "invalid_resource"},
	}
	for name, c := range cases {
		rec := doPolicy(t, rt, cookie, http.MethodPost, tokensBasePath, c.body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.code) {
			if name == "mismatch" && rec.Code == http.StatusForbidden {
				continue // refused by step-up first, which is also not a mint
			}
			t.Fatalf("%s = %d %s", name, rec.Code, rec.Body)
		}
	}
	if f.mints.Load() != 0 {
		t.Fatal("a refused mint reached Cloudflare")
	}
}

func TestCloudflareTokenMintNeedsStepUpAndKeepsValueOut(t *testing.T) {
	f, rt, cookie, db := tokensSetup(t)
	var logs bytes.Buffer
	rt.logger = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	body := `{"name":"ci","permission_groups":["Zone Read"],"resources":["zone/` + tokensZoneID + `"],"ttl_days":7,"dry_run":false}`

	dry := doPolicy(t, rt, cookie, http.MethodPost, tokensBasePath, strings.Replace(body, `"dry_run":false`, `"dry_run":true`, 1))
	var plan struct {
		Critical bool `json:"critical"`
		StepUp   struct {
			Required bool `json:"required"`
		} `json:"step_up"`
		Plan struct {
			Name string `json:"name"`
		} `json:"plan"`
	}
	if err := json.Unmarshal(dry.Body.Bytes(), &plan); err != nil || dry.Code != http.StatusOK || !plan.Critical || !plan.StepUp.Required || plan.Plan.Name != "levelrail-ci" {
		t.Fatalf("dry run = %d %s", dry.Code, dry.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPost, tokensBasePath, body); rec.Code != http.StatusForbidden || f.mints.Load() != 0 {
		t.Fatalf("mint without step-up = %d %s", rec.Code, rec.Body)
	}

	grantStepUp(t, rt, cookie)
	rec := doPolicy(t, rt, cookie, http.MethodPost, tokensBasePath, body)
	if rec.Code != http.StatusCreated || f.mints.Load() != 1 || strings.Count(rec.Body.String(), tokensSecret) != 1 {
		t.Fatalf("mint = %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(logs.String(), tokensSecret) {
		t.Fatal("the minted value reached the logs")
	}
	entries, err := db.ListAuditEntries(t.Context(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		raw, _ := json.Marshal(e)
		if strings.Contains(string(raw), tokensSecret) {
			t.Fatalf("the minted value reached an audit row: %s", e.Action)
		}
		found = found || e.Action == "cloudflare.token.mint"
	}
	if !found {
		t.Fatal("no cloudflare.token.mint audit row")
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("a minted value must not be cacheable")
	}
}

func auditHasAction(t *testing.T, db *store.DB, action string) bool {
	t.Helper()
	entries, err := db.ListAuditEntries(t.Context(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Action == action {
			return true
		}
	}
	return false
}
