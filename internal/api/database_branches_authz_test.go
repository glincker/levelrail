package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbaudit"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/store"
)

// newBranchPolicyToken builds a read-only token with db:write on app-db and db:admin on app-db-pr-*.
func newBranchPolicyToken(t *testing.T, db *store.DB) string {
	t.Helper()
	const plain = "branch-pr-token" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(context.Background(), store.APIToken{ID: "tok_branch_pr", Name: "pr", TokenHash: hashToken(plain), Abilities: []string{AbilityRead}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	attachDoc(t, db, stmtDoc("Allow", `"db:write"`, `"database:app-db"`), store.PrincipalTypeToken, "tok_branch_pr")
	attachDoc(t, db, stmtDoc("Allow", `"db:admin"`, `"database:app-db-pr-*"`), store.PrincipalTypeToken, "tok_branch_pr")
	return plain
}

func branchTokenDo(rt *Router, plain, method, path, body string) int {
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, bearerRequest(method, path, body, plain))
	return rec.Code
}

func readyBranch(t *testing.T, db *store.DB, name string) {
	t.Helper()
	row, err := db.GetDatabaseBranch(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, p := range [][2]string{{"requested", "cloning"}, {"cloning", "credentials"}, {"credentials", "verifying"}, {"verifying", "ready"}} {
		if err := db.UpdateDatabaseBranchState(context.Background(), row.ID, p[0], p[1], "", now); err != nil {
			t.Fatalf("advance: %v", err)
		}
	}
}

func seedBranchPolicyDatabases(t *testing.T, db *store.DB) {
	t.Helper()
	res := &store.ServiceResources{MemoryBytes: 512 << 20}
	for _, n := range []string{"app-db", "other"} {
		if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: n, Engine: store.EnginePostgres, Version: "16", Resources: res}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBranchAPI_PolicyTokenManagesOwnPRBranches(t *testing.T) {
	rt, db, _, _ := newLiveBranchRouter(t)
	seedBranchPolicyDatabases(t, db)
	plain := newBranchPolicyToken(t, db)
	if code := branchTokenDo(rt, plain, http.MethodPost, "/api/v1/databases/app-db/branches", `{"name":"app-db-pr-7","mode":"schema"}`); code != http.StatusAccepted {
		t.Fatalf("create = %d", code)
	}
	if code := branchTokenDo(rt, plain, http.MethodGet, "/api/v1/databases/app-db/branches/app-db-pr-7", ""); code != http.StatusOK {
		t.Fatalf("show = %d", code)
	}
	readyBranch(t, db, "app-db-pr-7")
	if code := branchTokenDo(rt, plain, http.MethodDelete, "/api/v1/databases/app-db/branches/app-db-pr-7?confirm=app-db-pr-7", ""); code/100 != 2 {
		t.Fatalf("delete = %d", code)
	}
}

func TestBranchAPI_PolicyTokenCannotTouchParentOrOtherBranches(t *testing.T) {
	rt, db, cookie, _ := newLiveBranchRouter(t)
	seedBranchPolicyDatabases(t, db)
	plain := newBranchPolicyToken(t, db)
	branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/app-db/branches", `{"name":"app-db-pr-1","mode":"schema"}`)
	branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/other/branches", `{"name":"other-pr-1","mode":"schema"}`)
	readyBranch(t, db, "app-db-pr-1")
	readyBranch(t, db, "other-pr-1")
	for _, c := range []struct{ method, path, body string }{
		{http.MethodDelete, "/api/v1/databases/app-db", ""},
		{http.MethodDelete, "/api/v1/databases/other/branches/other-pr-1?confirm=other-pr-1", ""},
		{http.MethodGet, "/api/v1/databases/other/branches/other-pr-1", ""},
		{http.MethodPost, "/api/v1/databases/other/branches/other-pr-1/reset", `{"confirm":"other-pr-1"}`},
		{http.MethodDelete, "/api/v1/databases/app-db/branches/other-pr-1?confirm=other-pr-1", ""},
	} {
		if code := branchTokenDo(rt, plain, c.method, c.path, c.body); code != http.StatusForbidden && code != http.StatusNotFound {
			t.Errorf("%s %s = %d, want 403 or 404", c.method, c.path, code)
		}
	}
	if _, err := db.GetDatabaseBranch(context.Background(), "other-pr-1"); err != nil {
		t.Fatalf("other branch must survive: %v", err)
	}
}

func TestBranchAPI_FullCopyStillNeedsAdminOnParent(t *testing.T) {
	rt, db, _, _ := newLiveBranchRouter(t)
	seedBranchPolicyDatabases(t, db)
	plain := newBranchPolicyToken(t, db)
	if code := branchTokenDo(rt, plain, http.MethodPost, "/api/v1/databases/app-db/branches", `{"name":"app-db-pr-8","mode":"full"}`); code != http.StatusForbidden {
		t.Fatalf("full copy create = %d, want 403", code)
	}
}

func newBranchTokenWith(t *testing.T, db *store.DB, id string, abilities []string, docs ...string) string {
	t.Helper()
	plain := id + "-secret" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(context.Background(), store.APIToken{ID: id, Name: id, TokenHash: hashToken(plain), Abilities: abilities, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for _, d := range docs {
		attachDoc(t, db, d, store.PrincipalTypeToken, id)
	}
	return plain
}

func denied(code int) bool { return code == http.StatusForbidden || code == http.StatusNotFound }

func TestBranchAPI_GlobNameInForeignTreeIsRefused(t *testing.T) {
	rt, db, cookie, _ := newLiveBranchRouter(t)
	seedBranchPolicyDatabases(t, db)
	plain := newBranchPolicyToken(t, db)
	branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/other/branches", `{"name":"app-db-pr-9","mode":"schema"}`)
	readyBranch(t, db, "app-db-pr-9")
	for _, c := range []struct{ method, path, body string }{
		{http.MethodDelete, "/api/v1/databases/other/branches/app-db-pr-9?confirm=app-db-pr-9", ""},
		{http.MethodPost, "/api/v1/databases/other/branches/app-db-pr-9/promote", `{"confirm":"app-db-pr-9"}`},
		{http.MethodPatch, "/api/v1/databases/other/branches/app-db-pr-9", `{"protected":true}`},
		{http.MethodDelete, "/api/v1/databases/app-db/branches/app-db-pr-9?confirm=app-db-pr-9", ""},
	} {
		if code := branchTokenDo(rt, plain, c.method, c.path, c.body); !denied(code) {
			t.Errorf("%s %s = %d, want 403 or 404", c.method, c.path, code)
		}
	}
	if _, err := db.GetDatabaseBranch(context.Background(), "app-db-pr-9"); err != nil {
		t.Fatalf("foreign branch must survive: %v", err)
	}
}

func TestBranchAPI_ExplicitDenyBeatsBranchAdmin(t *testing.T) {
	rt, db, cookie, _ := newLiveBranchRouter(t)
	seedBranchPolicyDatabases(t, db)
	branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/app-db/branches", `{"name":"app-db-pr-2","mode":"schema"}`)
	readyBranch(t, db, "app-db-pr-2")
	allow := []string{stmtDoc("Allow", `"db:write"`, `"database:app-db"`), stmtDoc("Allow", `"db:admin"`, `"database:app-db-pr-*"`)}
	cases := []struct {
		name      string
		abilities []string
		extra     string
		method    string
		path      string
		body      string
	}{
		{"deny db:read on branch with admin allow", []string{AbilityRead}, stmtDoc("Deny", `"db:read"`, `"database:app-db-pr-*"`), http.MethodGet, "/api/v1/databases/app-db/branches/app-db-pr-2", ""},
		{"deny db:read on root with admin allow", []string{AbilityRead}, stmtDoc("Deny", `"db:read"`, `"database:app-db"`), http.MethodGet, "/api/v1/databases/app-db/branches/app-db-pr-2/schema-diff?against=app-db", ""},
		{"deny db:write on root with flat root", []string{AbilityRoot}, stmtDoc("Deny", `"db:write"`, `"database:app-db"`), http.MethodPost, "/api/v1/databases/app-db/branches/app-db-pr-2/reset", `{"confirm":"app-db-pr-2"}`},
		{"deny db:write on root with admin allow", []string{AbilityRead}, stmtDoc("Deny", `"db:write"`, `"database:app-db"`), http.MethodDelete, "/api/v1/databases/app-db/branches/app-db-pr-2?confirm=app-db-pr-2", ""},
		{"deny db:read on branch with flat root", []string{AbilityRoot}, stmtDoc("Deny", `"db:read"`, `"database:app-db-pr-2"`), http.MethodGet, "/api/v1/databases/app-db/branches/app-db-pr-2", ""},
	}
	for i, c := range cases {
		plain := newBranchTokenWith(t, db, "tok_deny_"+string(rune('a'+i)), c.abilities, append([]string{c.extra}, allow...)...)
		if code := branchTokenDo(rt, plain, c.method, c.path, c.body); !denied(code) {
			t.Errorf("%s: %s %s = %d, want 403 or 404", c.name, c.method, c.path, code)
		}
	}
	if _, err := db.GetDatabaseBranch(context.Background(), "app-db-pr-2"); err != nil {
		t.Fatalf("branch must survive: %v", err)
	}
}

func TestBranchAPI_FullBranchResetNeedsAdminOnParent(t *testing.T) {
	rt, db, cookie, _ := newLiveBranchRouter(t)
	seedBranchPolicyDatabases(t, db)
	plain := newBranchPolicyToken(t, db)
	if rec := branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/app-db/branches", `{"name":"app-db-pr-4","mode":"data"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("seed full branch = %d", rec.Code)
	}
	readyBranch(t, db, "app-db-pr-4")
	if code := branchTokenDo(rt, plain, http.MethodPost, "/api/v1/databases/app-db/branches/app-db-pr-4/reset", `{"confirm":"app-db-pr-4"}`); code != http.StatusForbidden {
		t.Fatalf("reset of a full branch = %d, want 403", code)
	}
}

func TestBranchAPI_HiddenRootLooksLikeMissing(t *testing.T) {
	f := newTeamFixture(t)
	cookie := f.cookies[allTeamRoles[0]]
	hiddenCode, hiddenBody := teamDo(t, f.rt, http.MethodGet, "/api/v1/databases/"+dbB+"/branches/zz-missing", "", func(req *http.Request) { req.AddCookie(cookie) })
	missingCode, missingBody := teamDo(t, f.rt, http.MethodGet, "/api/v1/databases/"+dbA+"/branches/zz-missing", "", func(req *http.Request) { req.AddCookie(cookie) })
	if hiddenCode != http.StatusNotFound || missingCode != http.StatusNotFound || !strings.Contains(hiddenBody, `"branch not found"`) || !strings.Contains(missingBody, `"branch not found"`) {
		t.Fatalf("hidden = %d %q, missing = %d %q", hiddenCode, hiddenBody, missingCode, missingBody)
	}
}

func TestBranchAPI_WeakerDenyBlocksImpliedRead(t *testing.T) {
	rt, db, cookie, _ := newLiveBranchRouter(t)
	seedBranchPolicyDatabases(t, db)
	branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/app-db/branches", `{"name":"app-db-pr-2","mode":"schema"}`)
	readyBranch(t, db, "app-db-pr-2")
	plain := newBranchTokenWith(t, db, "tok_weaker", []string{AbilityRead},
		stmtDoc("Allow", `"db:write"`, `"database:app-db"`), stmtDoc("Allow", `"db:admin"`, `"database:app-db-pr-*"`),
		stmtDoc("Deny", `"db:write"`, `"database:app-db-pr-*"`))
	if code := branchTokenDo(rt, plain, http.MethodGet, "/api/v1/databases/app-db/branches/app-db-pr-2", ""); !denied(code) {
		t.Fatalf("show with a Deny on db:write = %d, want 403 or 404", code)
	}
}

func TestBranchAPI_RootDenyOnAdminHoldsForFlatRoot(t *testing.T) {
	rt, db, cookie, _ := newLiveBranchRouter(t)
	seedBranchPolicyDatabases(t, db)
	branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/app-db/branches", `{"name":"app-db-pr-2","mode":"schema"}`)
	readyBranch(t, db, "app-db-pr-2")
	plain := newBranchTokenWith(t, db, "tok_rootdeny", []string{AbilityRoot}, stmtDoc("Deny", `"db:admin"`, `"database:app-db"`))
	for _, c := range []struct{ method, path, body string }{
		{http.MethodDelete, "/api/v1/databases/app-db/branches/app-db-pr-2?confirm=app-db-pr-2", ""},
		{http.MethodPost, "/api/v1/databases/app-db/branches/app-db-pr-2/promote", `{"confirm":"app-db-pr-2"}`},
		{http.MethodPost, "/api/v1/databases/app-db/branches/app-db-pr-2/reset", `{"confirm":"app-db-pr-2"}`},
	} {
		if code := branchTokenDo(rt, plain, c.method, c.path, c.body); !denied(code) {
			t.Errorf("%s %s = %d, want 403 or 404", c.method, c.path, code)
		}
	}
	if _, err := db.GetDatabaseBranch(context.Background(), "app-db-pr-2"); err != nil {
		t.Fatalf("branch must survive: %v", err)
	}
}

func TestBranchAPI_PolicyTokenPatchesAndPromotesOwnBranch(t *testing.T) {
	rt, db, cookie, _ := newLiveBranchRouter(t)
	seedBranchPolicyDatabases(t, db)
	plain := newBranchPolicyToken(t, db)
	branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/app-db/branches", `{"name":"app-db-pr-6","mode":"schema"}`)
	readyBranch(t, db, "app-db-pr-6")
	if code := branchTokenDo(rt, plain, http.MethodPatch, "/api/v1/databases/app-db/branches/app-db-pr-6", `{"protected":true}`); code != http.StatusOK {
		t.Fatalf("patch = %d", code)
	}
	if code := branchTokenDo(rt, plain, http.MethodPatch, "/api/v1/databases/app-db/branches/app-db-pr-6", `{"protected":false}`); code != http.StatusOK {
		t.Fatalf("unprotect = %d", code)
	}
	if code := branchTokenDo(rt, plain, http.MethodPost, "/api/v1/databases/app-db/branches/app-db-pr-6/promote", `{"confirm":"app-db-pr-6"}`); code != http.StatusOK {
		t.Fatalf("promote = %d", code)
	}
}

func TestBranchAPI_NestedBranchPathNameIsChecked(t *testing.T) {
	rt, db, cookie, _ := newLiveBranchRouter(t)
	seedBranchPolicyDatabases(t, db)
	branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/app-db/branches", `{"name":"app-db-pr-5","mode":"schema"}`)
	readyBranch(t, db, "app-db-pr-5")
	if rec := branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/app-db/branches", `{"name":"app-db-pr-5-x","mode":"schema","parent":"app-db-pr-5"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("nested create = %d %s", rec.Code, rec.Body.String())
	}
	plain := newBranchPolicyToken(t, db)
	if code := branchTokenDo(rt, plain, http.MethodGet, "/api/v1/databases/app-db-pr-5/branches/app-db-pr-5-x", ""); code != http.StatusOK {
		t.Fatalf("nested show = %d", code)
	}
	denyMid := newBranchTokenWith(t, db, "tok_nested", []string{AbilityRead},
		stmtDoc("Allow", `"db:write"`, `"database:app-db"`), stmtDoc("Allow", `"db:admin"`, `"database:app-db-pr-*"`),
		stmtDoc("Deny", `"db:read"`, `"database:app-db-pr-5"`))
	if code := branchTokenDo(rt, denyMid, http.MethodGet, "/api/v1/databases/app-db-pr-5/branches/app-db-pr-5-x", ""); !denied(code) {
		t.Fatalf("nested show with a denied path database = %d, want 403 or 404", code)
	}
}

func TestBranchAPI_HiddenRootWithRealBranchLooksLikeMissing(t *testing.T) {
	f := newTeamFixture(t)
	now := time.Now().UTC().Format(time.RFC3339)
	if err := f.db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "teamb-real", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.CreateDatabaseBranch(context.Background(), store.DatabaseBranch{ID: "bch_real", DatabaseName: "teamb-real", ParentName: dbB, RootName: dbB, Mode: "schema", Source: "live", State: "ready", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	cookie := f.cookies[allTeamRoles[0]]
	do := func(branch string) (int, string) {
		return teamDo(t, f.rt, http.MethodGet, "/api/v1/databases/"+dbB+"/branches/"+branch, "", func(req *http.Request) { req.AddCookie(cookie) })
	}
	realCode, realBody := do("teamb-real")
	missCode, missBody := do("zz-missing")
	if realCode != http.StatusNotFound || missCode != http.StatusNotFound || !strings.Contains(realBody, `"branch not found"`) || !strings.Contains(missBody, `"branch not found"`) {
		t.Fatalf("real = %d %q, missing = %d %q", realCode, realBody, missCode, missBody)
	}
}

func TestBranchAPI_AuditRecordsResolvedRoot(t *testing.T) {
	rt, db, cookie, _ := newLiveBranchRouter(t)
	seedBranchPolicyDatabases(t, db)
	w := dbaudit.New(db, auditTestSettings{}, dbaudit.Options{FlushInterval: time.Hour})
	rt.WithDatabaseAudit(w)
	branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/app-db/branches", `{"name":"app-db-pr-3","mode":"schema"}`)
	okTok := newBranchPolicyToken(t, db)
	if code := branchTokenDo(rt, okTok, http.MethodGet, "/api/v1/databases/app-db/branches/app-db-pr-3", ""); code != http.StatusOK {
		t.Fatalf("show = %d", code)
	}
	w.Flush(context.Background())
	denyTok := newBranchTokenWith(t, db, "tok_audit", []string{AbilityRoot}, stmtDoc("Deny", `"db:read"`, `"database:app-db"`))
	if code := branchTokenDo(rt, denyTok, http.MethodGet, "/api/v1/databases/app-db/branches/app-db-pr-3", ""); !denied(code) {
		t.Fatalf("denied show = %d", code)
	}
	w.Flush(context.Background())
	if code := branchTokenDo(rt, denyTok, http.MethodGet, "/api/v1/databases/HOSTILE%20NAME/branches/zz", ""); !denied(code) && code != http.StatusBadRequest {
		t.Fatalf("hostile show = %d", code)
	}
	w.Flush(context.Background())
	rows, _, err := db.ListDatabaseStatementAudits(context.Background(), store.DatabaseStatementAuditFilter{DatabaseName: "app-db", Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	blank, _, err := db.ListDatabaseStatementAudits(context.Background(), store.DatabaseStatementAuditFilter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	rows = append(rows, blank...)
	sawOK, sawDenied := false, false
	for _, row := range rows {
		if strings.Contains(row.DatabaseName, "HOSTILE") || strings.Contains(row.BranchName, "HOSTILE") {
			t.Errorf("raw caller value in audit row: %+v", row)
		}
		// A refusal at the gate happens before the root is resolved, so its row names no database.
		if row.BranchName == "app-db-pr-3" && row.Outcome == "ok" && row.DatabaseName == "app-db" {
			sawOK = true
		}
		if row.BranchName == "app-db-pr-3" && row.Outcome == "denied" && row.DatabaseName == "" {
			sawDenied = true
		}
	}
	if !sawOK || !sawDenied {
		t.Fatalf("want an ok and a denied row naming the root, got %+v", rows)
	}
}

func TestBranchAPI_RootDatabaseNameLookingLikeBranchIsRefused(t *testing.T) {
	rt, db, cookie, _ := newLiveBranchRouter(t)
	seedBranchPolicyDatabases(t, db)
	rec := branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases", `{"name":"app-db-pr-12","engine":"postgres","version":"16"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("create = %d %s, want 409", rec.Code, rec.Body.String())
	}
}

func TestBranchRoutesApplyAgentGatesToTheBranch(t *testing.T) {
	experimental.Set(experimental.AIControl)
	t.Cleanup(func() { experimental.Set(experimental.All()...) })
	rt, db, cookie, _ := newLiveBranchRouter(t)
	seedBranchPolicyDatabases(t, db)
	ctx := t.Context()
	for _, n := range []string{"app-dev", "app-prod"} {
		branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/app-db/branches", `{"name":"`+n+`"}`)
		readyBranch(t, db, n)
	}
	for name, env := range map[string]string{"app-db": "env_dev", "app-dev": "env_dev", "app-prod": "env_production"} {
		if err := db.SetDatabaseEnvironment(ctx, name, env); err != nil {
			t.Fatal(err)
		}
	}
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/agents", `{"name":"reader","client_kind":"claude-code","abilities":["read","read:sensitive"]}`)
	var agent agentTokenResponse
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &agent) != nil {
		t.Fatalf("create agent = %d %s", rec.Code, rec.Body.String())
	}
	rootToken, _, err := MintAgentAPIToken(ctx, db, "agent-root", []string{AbilityRoot}, nil, agentIdentity{Name: "coder"}, "")
	if err != nil {
		t.Fatal(err)
	}
	type call struct{ method, suffix, body string }
	reads := []call{{http.MethodGet, "", ""}, {http.MethodGet, "/schema-diff", ""}}
	all := append([]call{
		{http.MethodPatch, "", `{"ttl":"30d"}`},
		{http.MethodPost, "/reset", `{"confirm":"NAME"}`},
		{http.MethodPost, "/promote", `{"confirm":"NAME"}`},
		{http.MethodDelete, "", `{"confirm":"NAME"}`},
	}, reads...)
	const base = "/api/v1/databases/app-db/branches/"
	for _, c := range []struct {
		name, token string
		kinds       []string
		calls       []call
	}{
		{"agent without production reach", agent.Token, []string{"dev", "production", "custom"}, reads},
		{"environment kind not allowed", rootToken, []string{"dev", "custom"}, all},
	} {
		if err := db.UpdateAIControlSettings(ctx, "admin", c.kinds, "test"); err != nil {
			t.Fatal(err)
		}
		rt.aiControlCache.invalidate()
		bound, err := rt.lookupBearerToken(ctx, c.token)
		if err != nil {
			t.Fatal(err)
		}
		link, err := rt.sessions.createPinned(bound.ID, bound.Abilities, "link")
		if err != nil {
			t.Fatal(err)
		}
		pinned := &http.Cookie{Name: sessionCookieName, Value: link, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}
		for caller, do := range map[string]func(method, path, body string) *httptest.ResponseRecorder{
			"bearer": func(m, p, b string) *httptest.ResponseRecorder { return gateDo(rt, m, p, c.token, b) },
			"pinned": func(m, p, b string) *httptest.ResponseRecorder { return branchDo(t, rt, pinned, m, p, b) },
		} {
			for _, k := range c.calls {
				send := func(branch string) *httptest.ResponseRecorder {
					return do(k.method, base+branch+k.suffix, strings.ReplaceAll(k.body, "NAME", branch))
				}
				missing := withoutRequestID(send("zz-missing").Body.String())
				if got := send("app-prod"); got.Code != http.StatusNotFound || withoutRequestID(got.Body.String()) != missing {
					t.Errorf("%s: %s %s %q = %d %s, want 404 %s", c.name, caller, k.method, k.suffix, got.Code, got.Body.String(), missing)
				}
			}
			if got := do(http.MethodGet, base+"app-dev", ""); got.Code != http.StatusOK {
				t.Errorf("%s: %s dev branch = %d %s, want 200", c.name, caller, got.Code, got.Body.String())
			}
		}
	}
	if row, err := db.GetDatabaseBranch(ctx, "app-prod"); err != nil || row.State != "ready" || row.ExpiryPreset != "default" {
		t.Errorf("production branch changed: %+v err %v", row, err)
	}
	if got := branchDo(t, rt, cookie, http.MethodGet, base+"app-prod", ""); got.Code != http.StatusOK {
		t.Errorf("user = %d %s", got.Code, got.Body.String())
	}
}

func TestBranchListCreateAndResetApplyAgentGatesToTheTree(t *testing.T) {
	experimental.Set(experimental.AIControl)
	t.Cleanup(func() { experimental.Set(experimental.All()...) })
	rt, db, cookie, _ := newLiveBranchRouter(t)
	seedBranchPolicyDatabases(t, db)
	ctx := t.Context()
	for _, n := range []string{"app-dev", "app-prod"} {
		branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/app-db/branches", `{"name":"`+n+`"}`)
		readyBranch(t, db, n)
	}
	for name, env := range map[string]string{"app-db": "env_production", "app-dev": "env_dev", "app-prod": "env_production"} {
		if err := db.SetDatabaseEnvironment(ctx, name, env); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.UpdateAIControlSettings(ctx, "admin", []string{"dev", "custom"}, "test"); err != nil {
		t.Fatal(err)
	}
	rt.aiControlCache.invalidate()
	token, _, err := MintAgentAPIToken(ctx, db, "agent-root", []string{AbilityRoot}, nil, agentIdentity{Name: "coder"}, "")
	if err != nil {
		t.Fatal(err)
	}
	bound, err := rt.lookupBearerToken(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	link, err := rt.sessions.createPinned(bound.ID, bound.Abilities, "link")
	if err != nil {
		t.Fatal(err)
	}
	pinned := &http.Cookie{Name: sessionCookieName, Value: link, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}
	const tree = "/api/v1/databases/app-dev/branches"
	for caller, do := range map[string]func(method, path, body string) *httptest.ResponseRecorder{
		"bearer": func(m, p, b string) *httptest.ResponseRecorder { return gateDo(rt, m, p, token, b) },
		"pinned": func(m, p, b string) *httptest.ResponseRecorder { return branchDo(t, rt, pinned, m, p, b) },
	} {
		for _, path := range []string{tree, tree + "/app-dev"} {
			got := do(http.MethodGet, path, "")
			body := got.Body.String()
			if got.Code != http.StatusOK || !strings.Contains(body, `"app-dev"`) || strings.Contains(body, "app-prod") || strings.Contains(body, "app-db") {
				t.Errorf("%s GET %s = %d %s, want only app-dev", caller, path, got.Code, body)
			}
		}
		missing := do(http.MethodPost, tree, `{"name":"copy-`+caller+`","parent":"zz-missing"}`)
		for _, parent := range []string{"app-db", "app-prod"} {
			got := do(http.MethodPost, tree, `{"name":"copy-`+caller+`","parent":"`+parent+`"}`)
			if got.Code != missing.Code || withoutRequestID(got.Body.String()) != withoutRequestID(missing.Body.String()) {
				t.Errorf("%s create from %s = %d %s, want %d %s", caller, parent, got.Code, got.Body.String(), missing.Code, missing.Body.String())
			}
		}
		if got := do(http.MethodPost, tree+"/app-dev/reset", `{"confirm":"app-dev"}`); got.Code != http.StatusNotFound {
			t.Errorf("%s reset = %d %s, want 404", caller, got.Code, got.Body.String())
		}
		if got := do(http.MethodPost, tree, `{"name":"kid-`+caller+`"}`); got.Code != http.StatusAccepted || strings.Contains(got.Body.String(), "app-db") {
			t.Errorf("%s create from the dev branch = %d %s, want 202 without the root name", caller, got.Code, got.Body.String())
		}
	}
	if row, err := db.GetDatabaseBranch(ctx, "app-dev"); err != nil || row.State != "ready" {
		t.Errorf("branch was reset: %+v err %v", row, err)
	}
	if body := branchDo(t, rt, cookie, http.MethodGet, tree, "").Body.String(); !strings.Contains(body, `"app-prod"`) || !strings.Contains(body, `"root":"app-db"`) {
		t.Errorf("user list = %s", body)
	}
}
