package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/store"
)

func policyTestSetup(t *testing.T) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: "img:latest", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	set := policy.Set{policy.RuleForbidLatestTag: {Mode: policy.ModeEnforce}}
	if err := db.SetDeployPolicy(context.Background(), policy.ScopeOrg, policy.OrgScopeID, set, "t"); err != nil {
		t.Fatal(err)
	}
	return rt, db, cookie
}

func TestPolicyException_WaivesOneAppUntilItEnds(t *testing.T) {
	t.Parallel()
	rt, db, cookie := policyTestSetup(t)
	ctx := context.Background()
	blocked := func() int {
		svc, err := db.GetDesiredService(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		vs, err := rt.policyBlocking(ctx, *svc, func(store.AppEvent) {})
		if err != nil {
			t.Fatal(err)
		}
		return len(vs)
	}
	if blocked() != 1 {
		t.Fatal("the rule should block before any exception")
	}
	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	body := `{"app":"web","rule":"forbid_latest_tag","reason":"moving next week","expires_at":"` + until + `"}`
	tmCall(t, rt, cookie, http.MethodPost, "/api/v1/deploy-policies/exceptions", body, http.StatusCreated, nil)
	if blocked() != 0 {
		t.Fatal("an active exception should not block")
	}
	var report complianceReport
	tmCall(t, rt, cookie, http.MethodGet, "/api/v1/deploy-policies/compliance", "", http.StatusOK, &report)
	if report.Failing != 0 || report.Excepted != 1 || report.RulesOn != 1 || len(report.Apps) != 1 || report.Apps[0].Findings[0].Exception == nil {
		t.Fatalf("report = %+v", report)
	}
}

func TestPolicyException_Refusals(t *testing.T) {
	t.Parallel()
	rt, db, cookie := policyTestSetup(t)
	future := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	far := time.Now().AddDate(2, 0, 0).UTC().Format(time.RFC3339)
	path := "/api/v1/deploy-policies/exceptions"
	grant := func(app, rule, reason, until string) string {
		return `{"app":"` + app + `","rule":"` + rule + `","reason":"` + reason + `","expires_at":"` + until + `"}`
	}
	tmCall(t, rt, cookie, http.MethodPost, path, grant("web", "forbid_latest_tag", "", future), http.StatusBadRequest, nil)
	tmCall(t, rt, cookie, http.MethodPost, path, grant("web", "forbid_latest_tag", "r", ""), http.StatusBadRequest, nil)
	tmCall(t, rt, cookie, http.MethodPost, path, grant("web", "forbid_latest_tag", "r", far), http.StatusBadRequest, nil)
	tmCall(t, rt, cookie, http.MethodPost, path, grant("web", "require_image_signature", "r", future), http.StatusBadRequest, nil)
	tmCall(t, rt, cookie, http.MethodPost, path, grant("gone", "forbid_latest_tag", "r", future), http.StatusNotFound, nil)

	token := seedMatrixToken(t, db, "writer", []string{AbilityWrite, AbilityDeploy})
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(grant("web", "forbid_latest_tag", "r", future)))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("non root grant = %d %s", rec.Code, rec.Body.String())
	}
}

func TestPolicyFix_PinNeedsADeployRecord(t *testing.T) {
	t.Parallel()
	rt, _, cookie := policyTestSetup(t)
	tmCall(t, rt, cookie, http.MethodPost, "/api/v1/deploy-policies/fixes", `{"app":"web","code":"policy_latest_tag_forbidden"}`, http.StatusConflict, nil)
}

func TestPolicyFix_OfferedOnlyWhenItClearsTheFinding(t *testing.T) {
	t.Parallel()
	on := true
	svc := store.DesiredService{Name: "web", Image: "nginx:latest"}
	pinned, limited, readOnly := svc, svc, svc
	pinned.Image = pinnedImageRef(svc.Image, "sha256:"+strings.Repeat("a", 64))
	limited.Resources = &store.ServiceResources{MemoryBytes: 1 << 20, NanoCPUs: 1}
	readOnly.Resources = &store.ServiceResources{ReadOnlyRootfs: &on}
	for rule, after := range map[string]store.DesiredService{
		policy.RuleForbidLatestTag: pinned, policy.RuleRequireDigest: pinned,
		policy.RuleRequireLimits: limited, policy.RuleRequireReadOnlyRoot: readOnly,
	} {
		set := policy.Set{rule: {Mode: policy.ModeWarn}}
		if clearsFinding(set, rule, svc) || !clearsFinding(set, rule, after) {
			t.Errorf("%s: the fixed app should be the only one that passes", rule)
		}
	}
}

func TestPolicyException_ExplicitDenyOnTheApp(t *testing.T) {
	t.Parallel()
	rt, db, _ := policyTestSetup(t)
	ends := time.Now().UTC().Add(time.Hour)
	row, err := db.AddPolicyException(context.Background(), store.PolicyException{App: "web", Rule: policy.RuleForbidLatestTag, Reason: "r", CreatedBy: "t", ExpiresAt: ends})
	if err != nil {
		t.Fatal(err)
	}
	denyTokenFor(t, db, AbilityRoot, "app:web")
	path := "/api/v1/deploy-policies/exceptions"
	body := `{"app":"web","rule":"` + policy.RuleForbidLatestTag + `","reason":"r","expires_at":"` + ends.Format(time.RFC3339) + `"}`
	for _, req := range []*http.Request{
		bearerRequest(http.MethodPost, path, body, "tok-ws"),
		bearerRequest(http.MethodDelete, path+"/"+strconv.FormatInt(row.ID, 10), "", "tok-ws"),
	} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s = %d %s, want 404", req.Method, rec.Code, rec.Body)
		}
	}
	if rows, err := db.ListPolicyExceptions(context.Background(), "web"); err != nil || len(rows) != 1 {
		t.Fatalf("exceptions = %+v, %v", rows, err)
	}
}
