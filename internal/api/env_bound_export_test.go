package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

func TestExportCarriesRedisLoginOnlyAfterStepUp(t *testing.T) {
	const redisPassword = "redis-fake-value"
	f := newEnvFixture(t)
	ctx := context.Background()
	for _, name := range []string{"cache", "open"} {
		if err := f.db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EngineRedis, Version: "7"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.rt.secrets.SetValueGuarded(ctx, "cache", database.RedisPasswordEnvKey, redisPassword, true); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:v1", Port: 3000, DatabaseEnv: map[string]store.DatabaseEnvRef{
		"REDIS_URL": {Database: "cache", Field: "url"}, "REDIS_PASSWORD": {Database: "cache", Field: "password"}, "OPEN_URL": {Database: "open", Field: "url"},
	}}); err != nil {
		t.Fatal(err)
	}

	refused := f.do(t, f.cookie, http.MethodPost, "/api/v1/apps/web/env/export", `{"format":"dotenv"}`, http.StatusForbidden)
	bound := f.do(t, f.cookie, http.MethodGet, "/api/v1/apps/web/env/bound", "", http.StatusOK)
	redacted := f.do(t, f.cookie, http.MethodGet, "/api/v1/apps/web/env/export", "", http.StatusOK)
	if strings.Contains(refused.Body.String()+bound.Body.String()+redacted.Body.String(), redisPassword) {
		t.Fatal("the password is readable without a step-up")
	}

	f.do(t, f.cookie, http.MethodPost, "/api/v1/auth/step-up", stepUpBody(testAdminPassword, stepUpActionExport), http.StatusOK)
	body := f.do(t, f.cookie, http.MethodPost, "/api/v1/apps/web/env/export", `{"format":"dotenv"}`, http.StatusOK).Body.String()
	for _, want := range []string{"REDIS_URL=redis://:" + redisPassword + "@db-cache:6379\n", "REDIS_PASSWORD=" + redisPassword + "\n", "OPEN_URL=redis://db-open:6379\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("export misses %q", want)
		}
	}
}

func TestBoundEnvWithoutLinksIsAnEmptyList(t *testing.T) {
	f := newEnvFixture(t)
	if err := f.db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: "img:v1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	rec := f.do(t, f.cookie, http.MethodGet, "/api/v1/apps/web/env/bound", "", http.StatusOK)
	if got := strings.TrimSpace(rec.Body.String()); got != "[]" {
		t.Fatalf("body = %s, want []", got)
	}
}

func TestRevealedExportNeedsRootOnEachLinkedDatabase(t *testing.T) {
	t.Setenv(envSecretReveal, revealPolicyAllow)
	t.Setenv(envSecretRevealTokens, "on")
	f := newEnvFixture(t)
	ctx := context.Background()
	pgKey, _ := database.PasswordSecretKey(store.EnginePostgres)
	for _, d := range []struct{ name, engine, key, value string }{
		{"main", store.EnginePostgres, pgKey, "main-fake-value"}, {"cache", store.EngineRedis, database.RedisPasswordEnvKey, "cache-fake-value"},
	} {
		if err := f.db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: d.name, Engine: d.engine, Version: "7"}); err != nil {
			t.Fatal(err)
		}
		if err := f.rt.secrets.SetValueGuarded(ctx, d.name, d.key, d.value, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:v1", Port: 3000, DatabaseEnv: map[string]store.DatabaseEnvRef{
		"MAIN_PASSWORD": {Database: "main", Field: "password"}, "MAIN_USER": {Database: "main", Field: "username"},
		"CACHE_URL": {Database: "cache", Field: "url"}, "CACHE_PASSWORD": {Database: "cache", Field: "password"},
	}}); err != nil {
		t.Fatal(err)
	}
	reader := []string{AbilityRead, AbilityReadSensitive}
	attach := func(id, principalType, principal, doc string) {
		t.Helper()
		if err := f.db.SavePolicy(ctx, store.Policy{ID: "pol_" + id, Name: id, Document: doc}); err != nil {
			t.Fatal(err)
		}
		if err := f.db.AttachPolicy(ctx, "att_"+id, "pol_"+id, principalType, principal); err != nil {
			t.Fatal(err)
		}
	}
	appOnly := storeUserWithAbilitiesForTest(t, f.db, "app-only@example.com", reader)
	oneDB := storeUserWithAbilitiesForTest(t, f.db, "one-db@example.com", reader)
	attach("allow", store.PrincipalTypeUser, oneDB.ID, `{"Statement":[{"Effect":"Allow","Action":["root"],"Resource":["database:cache"]}]}`)
	denied := storeUserWithAbilitiesForTest(t, f.db, "denied@example.com", []string{AbilityRoot})
	attach("deny", store.PrincipalTypeUser, denied.ID, `{"Statement":[{"Effect":"Deny","Action":["root"],"Resource":["database:main"]}]}`)
	root := storeUserWithAbilitiesForTest(t, f.db, "root@example.com", []string{AbilityRoot})
	agent := store.APIToken{ID: "t_agent", Name: "bot", TokenHash: hashToken("agent-fake-token"), OwnerUserID: root.ID, AgentID: "ag_1", AgentName: "bot",
		Abilities: append([]string{AbilitySecretsReveal}, reader...)}
	if err := f.db.SaveAPIToken(ctx, agent); err != nil {
		t.Fatal(err)
	}
	attach("agent", store.PrincipalTypeToken, agent.ID, `{"Statement":[{"Effect":"Allow","Action":["root"],"Resource":["database:*"]}]}`)

	audited := func() map[string]int {
		t.Helper()
		rows, err := f.db.ListAuditEntries(ctx, 500, nil, store.AuditEntryFilter{})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]int{}
		for _, row := range rows {
			if row.Method == dbRevealAuditAction {
				out[strings.TrimPrefix(row.Path, "/api/v1/databases/")]++
			}
		}
		return out
	}
	for _, c := range []struct {
		name, user  string
		main, cache bool
	}{
		{"app only", appOnly.ID, false, false},
		{"root on one database", oneDB.ID, false, true},
		{"root with a deny", denied.ID, false, true},
		{"root", root.ID, true, true},
	} {
		before := audited()
		cookie := sessionCookieForTest(t, f.rt, c.user)
		for _, db := range []string{"main", "cache"} {
			f.rt.envProtect.grants.issue(cookie.Value, c.user, stepUpActionManage, dbRevealStepUpApp+":"+db, stepUpMethodPassword, time.Minute, time.Now())
		}
		body := f.do(t, cookie, http.MethodPost, "/api/v1/apps/web/env/export", `{"format":"dotenv"}`, http.StatusOK).Body.String()
		after := audited()
		for db, want := range map[string]bool{"main": c.main, "cache": c.cache} {
			if got := strings.Contains(body, db+"-fake-value"); got != want {
				t.Errorf("%s: password of %s shown = %v, want %v", c.name, db, got, want)
			}
			if got := strings.Contains(body, "you may not reveal the credentials of database "+db); got == want {
				t.Errorf("%s: refusal note for %s = %v", c.name, db, got)
			}
			if got := after[db] - before[db]; (got == 1) != want || got > 1 {
				t.Errorf("%s: %d audit rows for %s", c.name, got, db)
			}
		}
		if !strings.Contains(body, "MAIN_USER=main\n") {
			t.Errorf("%s: a plain field was masked", c.name)
		}
	}

	if err := f.db.UpdateAIControlSettings(ctx, store.AIControlModeOperate, []string{store.EnvironmentKindDev}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetServiceEnvironment(ctx, "web", "env_dev"); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/web/env/export", strings.NewReader(`{"format":"json"}`))
	req.Header.Set("Authorization", "Bearer agent-fake-token")
	rec := f.serve(req)
	if body := rec.Body.String(); rec.Code != http.StatusOK || strings.Contains(body, "-fake-value") || !strings.Contains(body, "credentials of database main") {
		t.Errorf("agent export = %d, want 200 with both databases masked: %s", rec.Code, body)
	}
}

func TestRevealedExportHoldsDatabasesToTheDirectRevealStepUpAndLimit(t *testing.T) {
	t.Setenv(envSecretReveal, revealPolicyAllow)
	t.Setenv(envDBRevealPerMin, "1")
	f := newEnvFixture(t)
	ctx := context.Background()
	key, _ := database.PasswordSecretKey(store.EnginePostgres)
	env := map[string]store.DatabaseEnvRef{}
	for _, name := range []string{"one", "two"} {
		if err := f.db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
		if err := f.rt.secrets.SetValueGuarded(ctx, name, key, name+"-fake-value", true); err != nil {
			t.Fatal(err)
		}
		env["PASSWORD_"+strings.ToUpper(name)] = store.DatabaseEnvRef{Database: name, Field: "password"}
	}
	if err := f.db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:v1", Port: 3000, DatabaseEnv: env}); err != nil {
		t.Fatal(err)
	}
	export := func(password string, want int) string {
		t.Helper()
		body := `{"format":"dotenv"}`
		if password != "" {
			body = `{"format":"dotenv","step_up":{"method":"password","password":"` + password + `"}}`
		}
		out := f.do(t, f.cookie, http.MethodPost, "/api/v1/apps/web/env/export", body, want).Body.String()
		if want != http.StatusOK && strings.Contains(out, "-fake-value") {
			t.Fatal("a refused export carries a password")
		}
		return out
	}
	if out := export("", http.StatusOK); strings.Contains(out, "-fake-value") || !strings.Contains(out, "confirm it's you") {
		t.Errorf("the allow policy waived the database step-up: %s", out)
	}
	export("wrong-password", http.StatusForbidden)
	masked := f.do(t, f.cookie, http.MethodPost, "/api/v1/apps/web/env/export", `{}`, http.StatusOK)
	if masked.Header().Get(headerExportStepUp) != "true" {
		t.Error("the dashboard is not told that a step-up would unmask the databases")
	}
	// The dashboard answers with an export step-up and sends the same request again.
	f.do(t, f.cookie, http.MethodPost, "/api/v1/auth/step-up", stepUpBody(testAdminPassword, stepUpActionExport), http.StatusOK)
	retried := f.do(t, f.cookie, http.MethodPost, "/api/v1/apps/web/env/export", `{}`, http.StatusOK)
	if out := retried.Body.String(); retried.Header().Get(headerExportStepUp) != "" || !strings.Contains(out, "PASSWORD_ONE=one-fake-value") || strings.Contains(out, "two-fake-value") || !strings.Contains(out, "try again later for database two") {
		t.Errorf("the reveal limit of one per minute was not applied: %s", out)
	}
	// Another session holds no grant, so only the proof in the body gets it past the step-up to the limit.
	userID, _ := f.rt.currentSessionUserID(authedRequest(t, f.cookie, http.MethodGet, "/", ""))
	f.cookie = sessionCookieForTest(t, f.rt, userID)
	if out := export(testAdminPassword, http.StatusOK); strings.Contains(out, "confirm it's you") || !strings.Contains(out, "try again later for database one") {
		t.Errorf("a proof sent with the export was not accepted: %s", out)
	}
	if rec := f.serve(authedRequest(t, f.cookie, http.MethodPost, "/api/v1/databases/two/credentials/reveal", `{"step_up":{"method":"password","password":"`+testAdminPassword+`"}}`)); rec.Code != http.StatusTooManyRequests {
		t.Errorf("direct reveal after the export = %d, want 429 from the shared limit", rec.Code)
	}
}

func TestRevealedExportNeedsBucketRightForAccessKeys(t *testing.T) {
	t.Setenv(envSecretReveal, revealPolicyAllow)
	e, d := newBucketEnv(t)
	ctx := context.Background()
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	m := secrets.NewManager(e.db, mk)
	e.rt.secrets = m
	//nolint:gosec // fake bucket keys for this test, not credentials
	for field, v := range map[string]string{"access_key_id": "id-fake-value", "secret_access_key": "key-fake-value"} {
		if err := m.SetValueGuarded(ctx, store.BackupTargetSecretsKey(d.ID), field, v, true); err != nil {
			t.Fatal(err)
		}
	}
	if rec := e.do(t, http.MethodPost, "/api/v1/storage/buckets", `{"name":"uploads","target_id":"`+d.ID+`","app_name":"web"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create bucket = %d: %s", rec.Code, rec.Body.String())
	}
	rows := func() int {
		t.Helper()
		entries, err := e.db.ListAuditEntries(ctx, 500, nil, store.AuditEntryFilter{})
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, row := range entries {
			if row.Action == auditActionBucketRevealed && strings.Contains(row.Detail, "uploads") {
				n++
			}
		}
		return n
	}
	reader := storeUserWithAbilitiesForTest(t, e.db, "reader@example.com", []string{AbilityRead, AbilityReadSensitive})
	manager := storeUserWithAbilitiesForTest(t, e.db, "manager@example.com", []string{AbilityRead, AbilityReadSensitive, AbilityWriteSensitive})
	for _, c := range []struct {
		name, user string
		want       bool
	}{{"app reader", reader.ID, false}, {"bucket manager", manager.ID, true}} {
		before := rows()
		rec := httptest.NewRecorder()
		e.rt.Handler().ServeHTTP(rec, authedRequest(t, sessionCookieForTest(t, e.rt, c.user), http.MethodPost, "/api/v1/apps/web/env/export", `{"format":"dotenv"}`))
		body := rec.Body.String()
		if rec.Code != http.StatusOK || strings.Contains(body, "S3_ACCESS_KEY_ID=id-fake-value") != c.want || strings.Contains(body, "S3_SECRET_ACCESS_KEY=key-fake-value") != c.want {
			t.Errorf("%s: export = %d, keys shown want %v: %s", c.name, rec.Code, c.want, body)
		}
		if strings.Contains(body, "you may not reveal the access keys of bucket uploads") == c.want {
			t.Errorf("%s: refusal note wrong: %s", c.name, body)
		}
		if got := rows() - before; (got == 1) != c.want || got > 1 {
			t.Errorf("%s: %d bucket audit rows", c.name, got)
		}
	}
}

func TestBoundBucketKeysShownOnlyForALoadedS3Target(t *testing.T) {
	f := newEnvFixture(t)
	ctx := context.Background()
	for id, endpoint := range map[string]string{
		"s3": "https://s3.example.com", "az": store.AzureEndpointScheme + "https://acct.blob.core.windows.net",
		"dav": store.WebDAVEndpointScheme + "https://dav.example.com", "gone": "",
	} {
		if id != "gone" {
			if err := f.db.SaveBackupTarget(ctx, store.BackupTarget{ID: id, Name: id, Provider: store.BackupProviderCustom, Endpoint: endpoint, Bucket: "data", CreatedAt: "2026-08-14T00:00:00Z"}); err != nil {
				t.Fatal(err)
			}
		}
		for _, field := range []string{"access_key_id", "secret_access_key"} {
			if err := f.rt.secrets.SetValueGuarded(ctx, store.BackupTargetSecretsKey(id), field, "fake-"+field, true); err != nil {
				t.Fatal(err)
			}
		}
		b := store.StorageBucketBinding{Bucket: store.StorageBucket{ID: "b", Name: "b", TargetID: id}, AppName: "web", EnvPrefix: "S3"}
		for _, e := range f.rt.boundBucketEntries(ctx, b, revealDecision{ok: true}) {
			if !isSecretBucketSuffix(e.Field) {
				continue
			}
			if shown := !e.Masked && e.Value != ""; shown != (id == "s3") || (e.Masked && e.Value != "") {
				t.Errorf("%s %s: masked = %v, has value = %v", id, e.Key, e.Masked, e.Value != "")
			}
		}
	}
}
