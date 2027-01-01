package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/store"
)

type accessFake struct {
	setUp    bool
	denyIDPs bool
	calls    []string
}

// accessCloudflareFake serves two apps: app1 is managed with an allow policy for a and c, app2 is not.
func accessCloudflareFake(t *testing.T) *accessFake {
	t.Helper()
	f := &accessFake{setUp: true}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok := func(result string) {
			_, _ = fmt.Fprintf(w, `{"success":true,"result":%s,"result_info":{"page":1,"total_pages":1}}`, result)
		}
		const base = "/accounts/acc1/access"
		p := r.URL.Path
		f.calls = append(f.calls, r.Method+" "+p)
		_, _ = io.Copy(io.Discard, r.Body)
		switch {
		case p == base+"/organizations":
			if !f.setUp {
				w.WriteHeader(http.StatusNotFound)
				_, _ = fmt.Fprint(w, `{"success":false,"errors":[{"code":12000,"message":"no org"}]}`)
				return
			}
			ok(`{"auth_domain":"team.cloudflareaccess.com"}`)
		case p == base+"/identity_providers":
			if f.denyIDPs {
				w.WriteHeader(http.StatusForbidden)
				_, _ = fmt.Fprint(w, `{"success":false,"errors":[{"code":10000,"message":"denied"}]}`)
				return
			}
			ok(`[{"id":"idp1","name":"GitHub","type":"github"}]`)
		case p == base+"/apps" && r.Method == http.MethodGet:
			ok(`[{"id":"app1","name":"wiki.example.com managed-by: levelrail","domain":"wiki.example.com","type":"self_hosted","session_duration":"24h"},{"id":"app2","name":"legacy","domain":"old.example.com","type":"saas","session_duration":"12h"}]`)
		case p == base+"/apps" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			ok(`{"id":"app9","aud":"aud9"}`)
		case p == base+"/apps/app1":
			ok(`{"id":"app1","name":"wiki.example.com managed-by: levelrail","domain":"wiki.example.com","type":"self_hosted","session_duration":"24h"}`)
		case p == base+"/apps/app2":
			ok(`{"id":"app2","name":"legacy","domain":"old.example.com","type":"saas","session_duration":"12h"}`)
		case p == base+"/apps/app9":
			ok(`{"id":"app9","name":"new.example.com managed-by: levelrail","domain":"new.example.com","type":"self_hosted","session_duration":"24h"}`)
		case p == base+"/apps/app1/policies" && r.Method == http.MethodGet:
			ok(`[{"id":"pol1","name":"allow sign-ins managed-by: levelrail","decision":"allow","precedence":1,"include":[{"email":{"email":"a@x.test"}},{"email":{"email":"c@x.test"}}]}]`)
		case strings.HasSuffix(p, "/policies") && r.Method == http.MethodGet:
			ok(`[{"id":"pol2","name":"open","decision":"bypass","precedence":1,"include":[{"everyone":{}}]}]`)
		default:
			ok(`{"id":"x"}`)
		}
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })
	return f
}

// accessMember is a user holding access.write and view on the Access area only.
func accessMember(t *testing.T) (*Router, *store.DB, string) {
	t.Helper()
	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	bootstrapTestAdmin(t, db)
	ctx := context.Background()
	if err := db.CreateUser(ctx, store.User{ID: "member", Email: "member@x.test", DisplayName: "member", Abilities: []string{"read", "write:sensitive"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateCloudflareGrant(ctx, store.CloudflareGrant{ID: "cfg_acc", OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: "account/area:access",
		Actions: []string{store.CloudflareActionAccessWrite, store.CloudflareActionView}, CreatedBy: "seed", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	const plain = "access-member-token"
	if err := rt.tokens.SaveAPIToken(ctx, store.APIToken{ID: "tok_acc", Name: "t", TokenHash: hashToken(plain),
		Abilities: []string{AbilityRead, AbilityWriteSensitive}, OwnerUserID: "member"}); err != nil {
		t.Fatal(err)
	}
	return rt, db, plain
}

func accessReq(rt *Router, method, path, body, tok string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, bearerRequest(method, path, body, tok))
	return rec
}

func TestCloudflareAccessListMapsPoliciesAndNotSetUp(t *testing.T) {
	f := accessCloudflareFake(t)
	rt, _, tok := accessMember(t)
	rec := accessReq(rt, http.MethodGet, "/api/v1/cloudflare/access/apps", "", tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		TeamDomain *string `json:"team_domain"`
		Apps       []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Type     string `json:"type"`
			Managed  bool   `json:"levelrail_managed"`
			Policies []struct {
				Decision string `json:"decision"`
				Include  struct {
					Emails   []string `json:"emails"`
					Everyone bool     `json:"everyone"`
				} `json:"include"`
			} `json:"policies"`
		} `json:"apps"`
		Sources map[string]string `json:"sources"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Apps) != 2 {
		t.Fatalf("decode %v: %s", err, rec.Body)
	}
	wiki, legacy := out.Apps[1], out.Apps[0]
	if out.Apps[0].ID != "app2" {
		wiki, legacy = out.Apps[0], out.Apps[1]
	}
	if out.TeamDomain == nil || !wiki.Managed || wiki.Name != "wiki.example.com" || len(wiki.Policies) != 1 || len(wiki.Policies[0].Include.Emails) != 2 {
		t.Fatalf("wiki = %+v team %v", wiki, out.TeamDomain)
	}
	if legacy.Managed || legacy.Type != "saas" || legacy.Policies[0].Decision != "bypass" || !legacy.Policies[0].Include.Everyone {
		t.Fatalf("legacy = %+v", legacy)
	}
	f.setUp = false
	cloudflareHubLayer.reset() // the upstream changed under the read cache
	rec = accessReq(rt, http.MethodGet, "/api/v1/cloudflare/access/apps", "", tok)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"not_set_up"`) || !strings.Contains(rec.Body.String(), `"team_domain":null`) {
		t.Fatalf("not set up = %d %s", rec.Code, rec.Body)
	}
}

func TestCloudflareAccessCreateRefusesEmptyAndEveryoneRule(t *testing.T) {
	accessCloudflareFake(t)
	rt, db, tok := accessMember(t)
	for _, rule := range []string{`{"emails":[],"email_domains":[],"idp_ids":[]}`, `{"everyone":true}`, `{"emails":["a@x.test"],"everyone":true}`} {
		rec := accessReq(rt, http.MethodPost, "/api/v1/cloudflare/access/apps", `{"domain":"new.example.com","rule":`+rule+`}`, tok)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_access_rule"`) {
			t.Fatalf("rule %s = %d %s", rule, rec.Code, rec.Body)
		}
	}
	if rec := accessReq(rt, http.MethodPost, "/api/v1/cloudflare/access/apps", `{"domain":"wiki.example.com","rule":{"emails":["a@x.test"]}}`, tok); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"access_app_exists"`) {
		t.Fatalf("duplicate = %d %s", rec.Code, rec.Body)
	}
	if n, _ := r2AuditCount(t, db, "cloudflare.access.app.create"); n != 0 {
		t.Fatalf("refusals wrote %d audit rows", n)
	}
}

func TestCloudflareAccessCreateWritesOneAuditRow(t *testing.T) {
	f := accessCloudflareFake(t)
	rt, db, tok := accessMember(t)
	if rec := accessReq(rt, http.MethodPost, "/api/v1/cloudflare/access/apps", `{"domain":"new.example.com","rule":{"emails":["a@x.test"]},"dry_run":true}`, tok); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"critical":false`) || !strings.Contains(rec.Body.String(), `"create"`) {
		t.Fatalf("dry run = %d %s", rec.Code, rec.Body)
	}
	rec := accessReq(rt, http.MethodPost, "/api/v1/cloudflare/access/apps", `{"domain":"new.example.com","rule":{"emails":["a@x.test"]}}`, tok)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	n, detail := r2AuditCount(t, db, "cloudflare.access.app.create")
	if n != 1 || !strings.Contains(detail, "new.example.com") || strings.Contains(detail, "access-member-token") {
		t.Fatalf("audit rows = %d detail %s", n, detail)
	}
	posts := 0
	for _, c := range f.calls {
		if c == "POST /accounts/acc1/access/apps" {
			posts++
		}
	}
	if posts != 1 {
		t.Fatalf("dry run must not create: %d posts", posts)
	}
}

func TestCloudflareAccessWideningPatchNeedsStepUpNarrowingDoesNot(t *testing.T) {
	accessCloudflareFake(t)
	rt, db, tok := accessMember(t)
	patch := func(body string) *httptest.ResponseRecorder {
		return accessReq(rt, http.MethodPatch, "/api/v1/cloudflare/access/apps/app1", body, tok)
	}
	if rec := patch(`{"rule":{"emails":["a@x.test","c@x.test","b@x.test"]}}`); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "step_up") {
		t.Fatalf("widen = %d %s", rec.Code, rec.Body)
	}
	if rec := patch(`{"rule":{"emails":["a@x.test","c@x.test","b@x.test"]},"dry_run":true}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"widens":true`) || !strings.Contains(rec.Body.String(), `"critical":true`) {
		t.Fatalf("widen dry run = %d %s", rec.Code, rec.Body)
	}
	if n, _ := r2AuditCount(t, db, "cloudflare.access.app.update"); n != 0 {
		t.Fatalf("a refused widen wrote %d audit rows", n)
	}
	if rec := patch(`{"rule":{"emails":["a@x.test"]}}`); rec.Code != http.StatusOK {
		t.Fatalf("narrow = %d %s", rec.Code, rec.Body)
	}
	if n, _ := r2AuditCount(t, db, "cloudflare.access.app.update"); n != 1 {
		t.Fatalf("narrow audit rows = %d", n)
	}
}

func TestCloudflareAccessDeleteUnmanagedNeedsForce(t *testing.T) {
	accessCloudflareFake(t)
	rt, db, tok := accessMember(t)
	del := func(q string) *httptest.ResponseRecorder {
		return accessReq(rt, http.MethodDelete, "/api/v1/cloudflare/access/apps/app2"+q, "", tok)
	}
	if rec := del(""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"access_app_unmanaged"`) {
		t.Fatalf("unmanaged = %d %s", rec.Code, rec.Body)
	}
	if rec := del("?force=true&dry_run=true"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"exposes"`) || !strings.Contains(rec.Body.String(), `"critical":true`) {
		t.Fatalf("dry run = %d %s", rec.Code, rec.Body)
	}
	if rec := del("?force=true"); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "step_up") {
		t.Fatalf("delete without step-up = %d %s", rec.Code, rec.Body)
	}
	if n, _ := r2AuditCount(t, db, "cloudflare.access.app.delete"); n != 0 {
		t.Fatalf("refusals wrote %d audit rows", n)
	}
}

func TestCloudflareAccessDenyBlocksWrites(t *testing.T) {
	accessCloudflareFake(t)
	rt, db, tok := accessMember(t)
	ctx := context.Background()
	body := `{"domain":"new.example.com","rule":{"emails":["a@x.test"]},"dry_run":true}`
	if rec := accessReq(rt, http.MethodPost, "/api/v1/cloudflare/access/apps", body, tok); rec.Code != http.StatusOK {
		t.Fatalf("before deny = %d %s", rec.Code, rec.Body)
	}
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_acc_deny", Name: "deny", Document: `{"Statement":[{"Effect":"Deny","Action":["write:sensitive"],"Resource":["cloudflare:account/area:access"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_acc_deny", "pol_acc_deny", store.PrincipalTypeUser, "member"); err != nil {
		t.Fatal(err)
	}
	if rec := accessReq(rt, http.MethodPost, "/api/v1/cloudflare/access/apps", body, tok); rec.Code != http.StatusForbidden {
		t.Fatalf("under a Deny = %d, want 403", rec.Code)
	}
}

func TestCloudflareAccessCreateUnderCoveringAppIsCritical(t *testing.T) {
	accessCloudflareFake(t)
	rt, _, tok := accessMember(t)
	body := `{"domain":"wiki.example.com/admin","rule":{"emails":["a@x.test"]}`
	if rec := accessReq(rt, http.MethodPost, "/api/v1/cloudflare/access/apps", body+`}`, tok); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "step_up") {
		t.Fatalf("covered create = %d %s", rec.Code, rec.Body)
	}
	rec := accessReq(rt, http.MethodPost, "/api/v1/cloudflare/access/apps", body+`,"dry_run":true}`, tok)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"critical":true`) || !strings.Contains(rec.Body.String(), `"overrides":{"domain":"wiki.example.com","id":"app1"}`) {
		t.Fatalf("covered dry run = %d %s", rec.Code, rec.Body)
	}
	apps := []cloudflarehub.AccessApp{{ID: "w", Domain: "*.example.com"}}
	if _, ok := accessCovering(apps, "a.example.com"); !ok {
		t.Fatal("a wildcard parent must cover a child host")
	}
	if _, ok := accessCovering(apps, "a.other.com"); ok {
		t.Fatal("a wildcard must not cover another zone")
	}
}

func TestCloudflareAccessRefusesSpoofedMarkerName(t *testing.T) {
	accessCloudflareFake(t)
	rt, _, tok := accessMember(t)
	for _, name := range []string{"x managed-by: levelrail", "x Managed-By:levelrail", "x  managed-by", "managed-by:  LEVELRAIL"} {
		b, _ := json.Marshal(map[string]any{"domain": "new.example.com", "name": name, "rule": map[string]any{"emails": []string{"a@x.test"}}})
		if rec := accessReq(rt, http.MethodPost, "/api/v1/cloudflare/access/apps", string(b), tok); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_access_name"`) {
			t.Fatalf("create name %q = %d %s", name, rec.Code, rec.Body)
		}
		pb, _ := json.Marshal(map[string]any{"name": name, "force": true})
		if rec := accessReq(rt, http.MethodPatch, "/api/v1/cloudflare/access/apps/app2", string(pb), tok); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_access_name"`) {
			t.Fatalf("patch name %q = %d %s", name, rec.Code, rec.Body)
		}
	}
}

func TestCloudflareAccessLongerSessionIsWidening(t *testing.T) {
	accessCloudflareFake(t)
	rt, _, tok := accessMember(t)
	patch := func(body string) *httptest.ResponseRecorder {
		return accessReq(rt, http.MethodPatch, "/api/v1/cloudflare/access/apps/app1", body, tok)
	}
	if rec := patch(`{"session_duration":"48h"}`); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "step_up") {
		t.Fatalf("longer session = %d %s", rec.Code, rec.Body)
	}
	if rec := patch(`{"session_duration":"48h","dry_run":true}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"widens":true`) {
		t.Fatalf("longer dry run = %d %s", rec.Code, rec.Body)
	}
	if rec := patch(`{"session_duration":"12h"}`); rec.Code != http.StatusOK {
		t.Fatalf("shorter session = %d %s", rec.Code, rec.Body)
	}
}

func TestAccessCoversTakeoverShapes(t *testing.T) {
	cases := []struct {
		e, d string
		want bool
	}{
		{"*.example.com", "a.example.com", true},
		{"*.example.com", "a.b.example.com", true},
		{"*.example.com", "example.com", false},
		{"*.example.com/admin", "a.example.com/admin", true},
		{"*.example.com/admin", "a.example.com/admin/x", true},
		{"*.example.com/admin", "a.example.com/other", false},
		{"app.example.com", "app.example.com/admin", true},
		{"app.example.com/*", "app.example.com/admin", true},
		{"app.example.com/admin*", "app.example.com/admin2", true},
		{"app.example.com/admin", "app.example.com/admin/users", true},
		{"app.example.com/admin", "app.example.com/administrator", false},
		{"app.example.com", "other.example.com", false},
	}
	for _, c := range cases {
		if got := accessCovers(c.e, c.d); got != c.want {
			t.Errorf("accessCovers(%q, %q) = %v, want %v", c.e, c.d, got, c.want)
		}
	}
	extra := cloudflarehub.AccessApp{ID: "x", Domain: "main.example.com", SelfHostedDomains: []string{"*.dev.example.com"}}
	if _, ok := accessCovering([]cloudflarehub.AccessApp{extra}, "a.dev.example.com"); !ok {
		t.Error("an extra destination must count as covering")
	}
	if !accessSessionLonger("", "720h") || accessSessionLonger("24h", "1h") || !accessSessionLonger("1h", "24h") {
		t.Error("session comparison must fail closed on an unreadable current value")
	}
}

func TestCloudflareAccessListReportsIDPError(t *testing.T) {
	f := accessCloudflareFake(t)
	f.denyIDPs = true
	rt, _, tok := accessMember(t)
	cloudflareHubLayer.reset()
	rec := accessReq(rt, http.MethodGet, "/api/v1/cloudflare/access/apps", "", tok)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"cloudflare_idps":"forbidden"`) {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
}
