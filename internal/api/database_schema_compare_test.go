package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestSchemaCompareNeedsReadOnBothDatabases(t *testing.T) {
	rt, db, cookie, _ := newLiveBranchRouter(t)
	seedBranchPolicyDatabases(t, db)
	get := func(token, path string) (int, string) {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodGet, path, "", token))
		return rec.Code, withoutRequestID(rec.Body.String())
	}
	const base = "/api/v1/databases/app-db/schema-compare?with="
	denyOther := newBranchTokenWith(t, db, "tok_cmp_deny", []string{AbilityRoot}, stmtDoc("Deny", `"db:read"`, `"database:other"`))
	deniedCode, deniedBody := get(denyOther, base+"other")
	missingCode, missingBody := get(denyOther, base+"zz-missing")
	if deniedCode != http.StatusNotFound || deniedCode != missingCode || deniedBody != missingBody {
		t.Fatalf("denied = %d %q, missing = %d %q, want the same 404", deniedCode, deniedBody, missingCode, missingBody)
	}
	onlyFirst := newBranchTokenWith(t, db, "tok_cmp_first", []string{AbilityRead}, stmtDoc("Allow", `"db:read"`, `"database:app-db"`))
	if code, body := get(onlyFirst, base+"other"); code != http.StatusNotFound || body != missingBody {
		t.Fatalf("no grant on the second = %d %q", code, body)
	}
	onlySecond := newBranchTokenWith(t, db, "tok_cmp_second", []string{AbilityRead}, stmtDoc("Allow", `"db:read"`, `"database:other"`))
	if code, _ := get(onlySecond, base+"other"); !denied(code) {
		t.Fatalf("no grant on the first = %d, want a refusal", code)
	}
	for _, with := range []string{"", "app-db"} {
		if rec := branchDo(t, rt, cookie, http.MethodGet, base+with, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("with=%q = %d, want 400", with, rec.Code)
		}
	}
	if err := db.SaveDesiredDatabase(t.Context(), store.DesiredDatabase{Name: "my", Engine: store.EngineMySQL, Version: "8"}); err != nil {
		t.Fatal(err)
	}
	if rec := branchDo(t, rt, cookie, http.MethodGet, base+"my", ""); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Postgres only") {
		t.Errorf("mysql = %d %s", rec.Code, rec.Body.String())
	}
}

func TestSchemaReadsApplyAgentGatesToEveryDatabase(t *testing.T) {
	rt, db, cookie, _ := newLiveBranchRouter(t)
	seedBranchPolicyDatabases(t, db)
	ctx := t.Context()
	branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/other/branches", `{"name":"other-dev"}`)
	readyBranch(t, db, "other-dev")
	for name, env := range map[string]string{"app-db": "env_dev", "main": "env_dev", "other": "env_production", "other-dev": "env_dev"} {
		if err := db.SetDatabaseEnvironment(ctx, name, env); err != nil {
			t.Fatal(err)
		}
	}
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/agents", `{"name":"reader","client_kind":"claude-code","abilities":["read","read:sensitive"]}`)
	var agent agentTokenResponse
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &agent) != nil {
		t.Fatalf("create agent = %d %s", rec.Code, rec.Body.String())
	}
	bound, err := rt.lookupBearerToken(ctx, agent.Token)
	if err != nil {
		t.Fatal(err)
	}
	link, err := rt.sessions.createPinned(bound.ID, bound.Abilities, "link")
	if err != nil {
		t.Fatal(err)
	}
	pinned := &http.Cookie{Name: sessionCookieName, Value: link, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}
	const compare = "/api/v1/databases/app-db/schema-compare?with="
	for _, kinds := range [][]string{{"dev", "production", "custom"}, {"dev", "custom"}} {
		if err := db.UpdateAIControlSettings(ctx, "operate", kinds, "test"); err != nil {
			t.Fatal(err)
		}
		rt.aiControlCache.invalidate()
		for caller, get := range map[string]func(string) *httptest.ResponseRecorder{
			"bearer": func(p string) *httptest.ResponseRecorder { return gateDo(rt, http.MethodGet, p, agent.Token, "") },
			"pinned": func(p string) *httptest.ResponseRecorder { return branchDo(t, rt, pinned, http.MethodGet, p, "") },
		} {
			missing := withoutRequestID(get(compare + "zz-missing").Body.String())
			for _, path := range []string{compare + "other", "/api/v1/databases/other-dev/branches/other-dev/schema-diff"} {
				if got := get(path); got.Code != http.StatusNotFound || withoutRequestID(got.Body.String()) != missing {
					t.Errorf("%s %v %s = %d %s, want %s", caller, kinds, path, got.Code, got.Body.String(), missing)
				}
			}
			// No container runtime here, so a request that passes every gate ends in 501.
			if got := get(compare + "main"); got.Code != http.StatusNotImplemented {
				t.Errorf("%s dev database = %d %s, want past the gates", caller, got.Code, got.Body.String())
			}
		}
	}
}

func TestSchemaCompareRefusesUnfinishedBranch(t *testing.T) {
	rt, db, cookie, _ := newLiveBranchRouter(t)
	seedBranchPolicyDatabases(t, db)
	branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/other/branches", `{"name":"other-pr-1"}`)
	const path = "/api/v1/databases/app-db/schema-compare?with=other-pr-1"
	if rec := branchDo(t, rt, cookie, http.MethodGet, path, ""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "branch_not_ready") {
		t.Fatalf("copying branch = %d %s", rec.Code, rec.Body.String())
	}
	deny := newBranchTokenWith(t, db, "tok_cmp_state", []string{AbilityRoot}, stmtDoc("Deny", `"db:read"`, `"database:other-pr-1"`))
	if rec := gateDo(rt, http.MethodGet, path, deny, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("denied caller sees the state: %d %s", rec.Code, rec.Body.String())
	}
}

func TestSchemaCompareAuditsBothDatabasesAndHonoursSuperuserReads(t *testing.T) {
	rt, db, fake, w := auditedRouter(t, false)
	fake.out = "json_agg\n[]\n"
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredDatabase(t.Context(), store.DesiredDatabase{Name: "second", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	run := func(mode string) string {
		if rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/settings/runtime/explorer.external_superuser_reads", `{"value":"`+mode+`"}`); rec.Code/100 != 2 {
			t.Fatalf("set %s = %d %s", mode, rec.Code, rec.Body.String())
		}
		if rec := viewerDo(t, rt, cookie, http.MethodGet, "/api/v1/databases/main/schema-compare?with=second", ""); rec.Code != http.StatusOK {
			t.Fatalf("compare = %d %s", rec.Code, rec.Body.String())
		}
		return strings.Join(fake.cmd, " ")
	}
	const refused = "could not prepare the read-only explorer role"
	if cmd := run("warn"); strings.Contains(cmd, refused) {
		t.Errorf("warn mode refuses the fallback: %s", cmd)
	}
	if cmd := run("refuse"); !strings.Contains(cmd, refused) {
		t.Errorf("refuse mode still falls back to the superuser: %s", cmd)
	}
	w.Flush(t.Context())
	for _, name := range []string{"main", "second"} {
		rows, _, err := db.ListDatabaseStatementAudits(t.Context(), store.DatabaseStatementAuditFilter{DatabaseName: name, Limit: 10})
		if err != nil || len(rows) != 2 || rows[0].Engine != store.EnginePostgres || rows[0].PrincipalID == "" {
			t.Errorf("%s audit rows = %+v err %v, want 2", name, rows, err)
		}
	}
}
