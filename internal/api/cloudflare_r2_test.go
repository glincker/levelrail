package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Joined at runtime so the scanner does not read the fixture as a real credential.
var (
	r2TestKeyID  = "AKIDR2" + "TESTKEY0001"
	r2TestSecret = "r2-test-" + "fixture-value-9f3a"
)

// r2Fake is an account with three buckets: alpha holds objects, beta hides its usage, gamma is empty.
func r2Fake(t *testing.T) *[]string {
	t.Helper()
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok := func(result string) {
			_, _ = fmt.Fprintf(w, `{"success":true,"result":%s,"result_info":{"page":1,"total_pages":1}}`, result)
		}
		const base = "/accounts/acc1/r2/buckets"
		p := r.URL.Path
		calls = append(calls, r.Method+" "+p)
		switch {
		case p == base+"/alpha/domains/custom" && r.Method == http.MethodGet:
			ok(`{"domains":[{"domain":"old.example.com","zoneId":"` + testZone + `","enabled":false}]}`)
		case p == base+"/delta/domains/custom" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusBadGateway)
			_, _ = fmt.Fprint(w, `{"success":false,"errors":[{"code":1,"message":"boom"}]}`)
		case p == base && r.Method == http.MethodGet:
			ok(`{"buckets":[{"name":"alpha","creation_date":"2026-12-01T00:00:00Z","location":"ENAM","storage_class":"Standard"},{"name":"beta","creation_date":"2026-12-02T00:00:00Z"},{"name":"gamma","creation_date":"2026-12-03T00:00:00Z"}]}`)
		case p == base && r.Method == http.MethodPost:
			var body struct {
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Name == "alpha" {
				w.WriteHeader(http.StatusConflict)
				_, _ = fmt.Fprint(w, `{"success":false,"errors":[{"code":10004,"message":"exists"}]}`)
				return
			}
			ok(`{"name":"` + body.Name + `","creation_date":"2026-12-14T00:00:00Z"}`)
		case p == base+"/alpha/usage":
			ok(`{"objectCount":"3","payloadSize":"2048"}`)
		case p == base+"/gamma/usage":
			ok(`{"objectCount":"0","payloadSize":"0"}`)
		case strings.HasSuffix(p, "/usage"):
			w.WriteHeader(http.StatusForbidden)
			_, _ = fmt.Fprint(w, `{"success":false,"errors":[{"code":10000,"message":"denied"}]}`)
		case strings.HasSuffix(p, "/domains/managed") && r.Method == http.MethodGet:
			ok(`{"enabled":false}`)
		case strings.HasSuffix(p, "/domains/custom") && r.Method == http.MethodGet:
			ok(`{"domains":[]}`)
		default:
			ok(`{}`)
		}
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })
	return &calls
}

func r2AuditCount(t *testing.T, db *store.DB, action string) (n int, detail string) {
	t.Helper()
	rows, err := db.ListAuditEntries(context.Background(), 200, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range rows {
		if e.Action == action {
			n++
			detail += e.Detail
		}
	}
	return n, detail
}

func TestCloudflareR2ListNullUsageAndBackupMatch(t *testing.T) {
	r2Fake(t)
	rt, db := newTestRouterWithBackupTargetTest(t, &fakeBackupSecretsSetter{}, &fakeBackupTargetTester{})
	rt.cloudflareHub = protectHubFake{}
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveBackupTarget(context.Background(), store.BackupTarget{ID: "bkt_g", Name: "nightly", Provider: store.BackupProviderR2, Endpoint: "https://acc1.r2.cloudflarestorage.com", Region: "auto", Bucket: "gamma", CreatedAt: "2026-12-10T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/r2/buckets", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Buckets []struct {
			Name          string `json:"name"`
			Location      string `json:"location"`
			Objects       *int64 `json:"objects"`
			Bytes         *int64 `json:"bytes"`
			BackupTargets []struct {
				ID string `json:"id"`
			} `json:"backup_targets"`
		} `json:"buckets"`
		Sources map[string]string `json:"sources"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Buckets) != 3 {
		t.Fatalf("decode %v: %s", err, rec.Body)
	}
	alpha, beta, gamma := out.Buckets[0], out.Buckets[1], out.Buckets[2]
	if alpha.Location != "enam" || alpha.Objects == nil || *alpha.Objects != 3 || *alpha.Bytes != 2048 {
		t.Fatalf("alpha = %+v", alpha)
	}
	if beta.Objects != nil || beta.Bytes != nil || beta.Location != "auto" || out.Sources["cloudflare"] != "ok" {
		t.Fatalf("beta must list with null usage: %+v sources %v", beta, out.Sources)
	}
	if len(gamma.BackupTargets) != 1 || gamma.BackupTargets[0].ID != "bkt_g" || len(alpha.BackupTargets) != 0 {
		t.Fatalf("backup targets not matched: %+v", out.Buckets)
	}
}

func TestCloudflareR2DeleteRefusals(t *testing.T) {
	r2Fake(t)
	rt, db := newTestRouterWithBackupTargetTest(t, &fakeBackupSecretsSetter{}, &fakeBackupTargetTester{})
	rt.cloudflareHub = protectHubFake{}
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveBackupTarget(context.Background(), store.BackupTarget{ID: "bkt_g", Name: "nightly", Provider: store.BackupProviderR2, Bucket: "gamma", CreatedAt: "2026-12-10T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	del := func(path string) *httptest.ResponseRecorder {
		return doPolicy(t, rt, cookie, http.MethodDelete, "/api/v1/cloudflare/r2/buckets/"+path, "")
	}
	if rec := del("alpha"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"bucket_not_empty"`) {
		t.Fatalf("not empty = %d %s", rec.Code, rec.Body)
	}
	if rec := del("gamma"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"bucket_in_use"`) {
		t.Fatalf("in use = %d %s", rec.Code, rec.Body)
	}
	rec := del("gamma?force=true&dry_run=true")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"critical":true`) || !strings.Contains(rec.Body.String(), `"step_up"`) {
		t.Fatalf("forced dry run = %d %s", rec.Code, rec.Body)
	}
	if rec := del("gamma?force=true"); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "step_up") {
		t.Fatalf("delete without step-up = %d %s", rec.Code, rec.Body)
	}
	if n, _ := r2AuditCount(t, db, "cloudflare.r2.bucket.delete"); n != 0 {
		t.Fatalf("refused deletes wrote %d audit rows", n)
	}
}

func TestCloudflareR2WritesAuditOnceAndBackupTargetKeepsKeysOut(t *testing.T) {
	r2Fake(t)
	secrets := &fakeBackupSecretsSetter{}
	rt, db := newTestRouterWithBackupTargetTest(t, secrets, &fakeBackupTargetTester{})
	rt.cloudflareHub = protectHubFake{}
	cookie := loginTestSession(t, rt, db)
	userID, _ := rt.currentSessionUserID(authedRequest(t, cookie, http.MethodGet, "/", ""))
	rt.envProtect.grants.issue(cookie.Value, userID, stepUpActionHubCritical, hubProviderCloudflare, stepUpMethodPassword, time.Minute, time.Now())

	if rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/r2/buckets", `{"name":"Bad_Name"}`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_bucket_name") {
		t.Fatalf("bad name = %d %s", rec.Code, rec.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/r2/buckets", `{"name":"alpha"}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "bucket_exists") {
		t.Fatalf("exists = %d %s", rec.Code, rec.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/r2/buckets", `{"name":"fresh-bucket","location":"weur"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	pub := `{"r2_dev":true,"domain":{"domain":"files.example.com","zone_id":"` + testZone + `","enabled":true}}`
	if rec := doPolicy(t, rt, cookie, http.MethodPut, "/api/v1/cloudflare/r2/buckets/gamma/public", pub); rec.Code != http.StatusOK {
		t.Fatalf("public = %d %s", rec.Code, rec.Body)
	}
	body := `{"name":"r2-gamma","access_key_id":"` + r2TestKeyID + `","secret_access_key":"` + r2TestSecret + `"}`
	rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/r2/buckets/gamma/backup-target", body)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("backup target = %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), r2TestKeyID) || strings.Contains(rec.Body.String(), r2TestSecret) {
		t.Fatalf("response carries the keys: %s", rec.Body)
	}
	if len(secrets.calls) != 2 {
		t.Fatalf("keys stored through the backup secrets path = %d calls", len(secrets.calls))
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/r2/buckets/gamma/backup-target", strings.Replace(body, "r2-gamma", "R2-GAMMA", 1)); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "target_exists") {
		t.Fatalf("duplicate target = %d %s", rec.Code, rec.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodDelete, "/api/v1/cloudflare/r2/buckets/beta", ""); rec.Code != http.StatusOK {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body)
	}
	for _, action := range []string{"cloudflare.r2.bucket.create", "cloudflare.r2.bucket.public.set", "cloudflare.r2.bucket.backup_target.create", "cloudflare.r2.bucket.delete"} {
		n, detail := r2AuditCount(t, db, action)
		if n != 1 {
			t.Fatalf("%s audit rows = %d, want 1", action, n)
		}
		if strings.Contains(detail, r2TestKeyID) || strings.Contains(detail, r2TestSecret) {
			t.Fatalf("%s row carries the keys: %s", action, detail)
		}
	}
	// A dry run plans and writes nothing.
	before, _ := r2AuditCount(t, db, "cloudflare.r2.bucket.create")
	if rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/r2/buckets?dry_run=true", `{"name":"planned-one"}`); rec.Code != http.StatusOK {
		t.Fatalf("dry run = %d %s", rec.Code, rec.Body)
	}
	if after, _ := r2AuditCount(t, db, "cloudflare.r2.bucket.create"); after != before {
		t.Fatalf("dry run wrote an audit row")
	}
}

func TestCloudflareR2PublicNeedsStepUpAndZoneGrant(t *testing.T) {
	r2Fake(t)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	bootstrapTestAdmin(t, db)
	ctx := context.Background()
	if err := db.CreateUser(ctx, store.User{ID: "member", Email: "member@x.test", DisplayName: "member", Abilities: []string{"read", "write:sensitive"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateCloudflareGrant(ctx, store.CloudflareGrant{ID: "cfg_r2", OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: "account/area:r2",
		Actions: []string{store.CloudflareActionR2Write, store.CloudflareActionView}, CreatedBy: "seed", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	const plain = "r2-member-token"
	if err := rt.tokens.SaveAPIToken(ctx, store.APIToken{ID: "tok_r2", Name: "t", TokenHash: hashToken(plain),
		Abilities: []string{AbilityRead, AbilityWriteSensitive, cloudflareActionAbility(store.CloudflareActionDNSWrite)}, OwnerUserID: "member"}); err != nil {
		t.Fatal(err)
	}
	put := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPut, "/api/v1/cloudflare/r2/buckets/gamma/public", body, plain))
		return rec
	}
	domain := `{"domain":{"domain":"files.example.com","zone_id":"` + testZone + `","enabled":true}}`
	if rec := put(domain); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "missing_grant") || !strings.Contains(rec.Body.String(), "cloudflare.dns.write") {
		t.Fatalf("domain without dns.write on the zone = %d %s", rec.Code, rec.Body)
	}
	if rec := put(`{"r2_dev":true}`); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "step_up") {
		t.Fatalf("public without step-up = %d %s", rec.Code, rec.Body)
	}
	if rec := put(`{"r2_dev":true,"dry_run":true}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"critical":true`) {
		t.Fatalf("public dry run = %d %s", rec.Code, rec.Body)
	}
	if rec := put(`{"r2_dev":false}`); rec.Code != http.StatusOK {
		t.Fatalf("turning public off is not critical: %d %s", rec.Code, rec.Body)
	}
}

func TestCloudflareR2DenyBlocksWrites(t *testing.T) {
	r2Fake(t)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	bootstrapTestAdmin(t, db)
	ctx := context.Background()
	if err := db.CreateUser(ctx, store.User{ID: "member", Email: "member@x.test", DisplayName: "member", Abilities: []string{"read", "write:sensitive"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateCloudflareGrant(ctx, store.CloudflareGrant{ID: "cfg_r2", OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: "account/area:r2",
		Actions: []string{store.CloudflareActionR2Write}, CreatedBy: "seed", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	const plain = "r2-deny-token"
	if err := rt.tokens.SaveAPIToken(ctx, store.APIToken{ID: "tok_r2d", Name: "t", TokenHash: hashToken(plain),
		Abilities: []string{AbilityRead, AbilityWriteSensitive}, OwnerUserID: "member"}); err != nil {
		t.Fatal(err)
	}
	create := func() int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, "/api/v1/cloudflare/r2/buckets", `{"name":"fresh-bucket","dry_run":true}`, plain))
		return rec.Code
	}
	if code := create(); code != http.StatusOK {
		t.Fatalf("create before deny = %d", code)
	}
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_r2_deny", Name: "deny", Document: `{"Statement":[{"Effect":"Deny","Action":["write:sensitive"],"Resource":["cloudflare:account/area:r2"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_r2_deny", "pol_r2_deny", store.PrincipalTypeUser, "member"); err != nil {
		t.Fatal(err)
	}
	if code := create(); code != http.StatusForbidden {
		t.Fatalf("create under a Deny = %d, want 403", code)
	}
}

func TestCloudflareR2BackupTargetNeedsWriteSensitive(t *testing.T) {
	r2Fake(t)
	rt, db := newTestRouterWithBackupTargetTest(t, &fakeBackupSecretsSetter{}, &fakeBackupTargetTester{})
	rt.cloudflareHub = protectHubFake{}
	bootstrapTestAdmin(t, db)
	ctx := context.Background()
	if err := db.CreateUser(ctx, store.User{ID: "reader", Email: "reader@x.test", DisplayName: "reader", Abilities: []string{"read"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateCloudflareGrant(ctx, store.CloudflareGrant{ID: "cfg_rd", OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: "account/area:r2",
		Actions: []string{store.CloudflareActionR2Write}, CreatedBy: "seed", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	cookie := sessionCookieForTest(t, rt, "reader")
	body := `{"name":"r2-x","access_key_id":"` + r2TestKeyID + `","secret_access_key":"` + r2TestSecret + `"}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/cloudflare/r2/buckets/gamma/backup-target", body))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("read-only user with an r2.write grant = %d %s", rec.Code, rec.Body)
	}
}

func TestCloudflareR2PublicRemoveAndPartialAudit(t *testing.T) {
	calls := r2Fake(t)
	rt, db := newTestRouterWithBackupTargetTest(t, &fakeBackupSecretsSetter{}, &fakeBackupTargetTester{})
	rt.cloudflareHub = protectHubFake{}
	cookie := loginTestSession(t, rt, db)
	userID, _ := rt.currentSessionUserID(authedRequest(t, cookie, http.MethodGet, "/", ""))
	rt.envProtect.grants.issue(cookie.Value, userID, stepUpActionHubCritical, hubProviderCloudflare, stepUpMethodPassword, time.Minute, time.Now())
	off := `{"domain":{"domain":"old.example.com","zone_id":"` + testZone + `","enabled":false}}`
	if rec := doPolicy(t, rt, cookie, http.MethodPut, "/api/v1/cloudflare/r2/buckets/alpha/public", off); rec.Code != http.StatusOK {
		t.Fatalf("remove = %d %s", rec.Code, rec.Body)
	}
	if !slices.Contains(*calls, "DELETE /accounts/acc1/r2/buckets/alpha/domains/custom/old.example.com") {
		t.Fatalf("remove did not send a DELETE: %v", *calls)
	}
	both := `{"r2_dev":true,"domain":{"domain":"files.example.com","zone_id":"` + testZone + `","enabled":true}}`
	if rec := doPolicy(t, rt, cookie, http.MethodPut, "/api/v1/cloudflare/r2/buckets/delta/public", both); rec.Code < 400 {
		t.Fatalf("partial apply should fail: %d %s", rec.Code, rec.Body)
	}
	n, detail := r2AuditCount(t, db, "cloudflare.r2.bucket.public.set")
	if n != 2 || !strings.Contains(detail, "failed_step") {
		t.Fatalf("partial apply audit rows = %d %s", n, detail)
	}
}
