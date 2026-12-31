package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

const policyFixPath = "/api/v1/deploy-policies/fixes"

func policyFixSetup(t *testing.T, rule string, usage bool) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	rt, db, tdb := newTestRouterWithTelemetry(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{
		Name: "web", Image: "img:v1", Port: 3000,
		Env: map[string]string{"A": "1"}, Domains: []string{"web.example.com"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDeployPolicy(ctx, policy.ScopeOrg, policy.OrgScopeID, policy.Set{rule: {Mode: policy.ModeWarn}}, "t"); err != nil {
		t.Fatal(err)
	}
	if usage {
		now := time.Now().UTC().Truncate(time.Second)
		var samples []telemetry.Sample
		for i := 0; i < 40; i++ {
			ts := now.Add(-time.Duration(i) * time.Hour)
			samples = append(samples,
				telemetry.Sample{ResourceID: "service:web", Metric: "memory_usage_bytes", Timestamp: ts, Value: 200 << 20},
				telemetry.Sample{ResourceID: "service:web", Metric: "cpu_percent", Timestamp: ts, Value: 20},
			)
		}
		if err := tdb.WriteSamples(ctx, samples); err != nil {
			t.Fatal(err)
		}
	}
	return rt, db, cookie
}

func policyFixApp(t *testing.T, db *store.DB) store.DesiredService {
	t.Helper()
	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	return *svc
}

func TestPolicyFix_LimitsPreviewsByDefaultAndKeepsTheRest(t *testing.T) {
	t.Parallel()
	rt, db, cookie := policyFixSetup(t, policy.RuleRequireLimits, true)
	before := policyFixApp(t, db)
	body := `{"app":"web","code":"` + policy.CodeLimitsRequired + `"}`
	unseen := `{"app":"web","code":"` + policy.CodeLimitsRequired + `","dry_run":false}`

	var preview policyFixResponse
	tmCall(t, rt, cookie, http.MethodPost, policyFixPath, body, http.StatusOK, &preview)
	if preview.Applied || preview.Restarts || len(preview.Changes) != 2 {
		t.Fatalf("preview = %+v", preview)
	}
	apply := `{"app":"web","code":"` + policy.CodeLimitsRequired + `","dry_run":false,"expected_plan_hash":"` + preview.PlanHash + `"}`

	reader := seedMatrixToken(t, db, "reader", []string{AbilityRead})
	// Holds write, but not on this app: the route lets it in and the applied request must refuse it.
	limited := "tok-limited"
	if err := db.SaveAPIToken(t.Context(), store.APIToken{ID: "limited", Name: "limited", TokenHash: hashToken(limited), Abilities: []string{AbilityRead, AbilityWrite}}); err != nil {
		t.Fatal(err)
	}
	if err := db.SavePolicy(t.Context(), store.Policy{ID: "pol_deny", Name: "deny", Document: `{"Statement":[{"Effect":"Deny","Action":["write"],"Resource":["app:web"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(t.Context(), "att_deny", "pol_deny", store.PrincipalTypeToken, "limited"); err != nil {
		t.Fatal(err)
	}
	as := func(token, payload string) int {
		req := httptest.NewRequest(http.MethodPost, policyFixPath, strings.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec.Code
	}
	for _, tc := range []struct {
		name, token, payload string
		want                 int
	}{
		{"read only preview", reader, body, http.StatusForbidden},
		{"read only apply", reader, apply, http.StatusForbidden},
		{"write denied on the app, preview", limited, body, http.StatusOK},
		{"write denied on the app, apply", limited, apply, http.StatusForbidden},
	} {
		if got := as(tc.token, tc.payload); got != tc.want {
			t.Fatalf("%s = %d, want %d", tc.name, got, tc.want)
		}
	}
	tmCall(t, rt, cookie, http.MethodPost, policyFixPath, unseen, http.StatusBadRequest, nil)
	if got := policyFixApp(t, db); !reflect.DeepEqual(got.Resources, before.Resources) {
		t.Fatalf("a preview or a refused apply wrote %+v", got.Resources)
	}

	var done policyFixResponse
	tmCall(t, rt, cookie, http.MethodPost, policyFixPath, apply, http.StatusOK, &done)
	after := policyFixApp(t, db)
	if !done.Applied || after.Resources == nil || after.Resources.MemoryBytes <= 0 || after.Resources.NanoCPUs <= 0 {
		t.Fatalf("applied = %+v, resources = %+v", done, after.Resources)
	}
	if after.Image != before.Image || !reflect.DeepEqual(after.Env, before.Env) || !reflect.DeepEqual(after.Domains, before.Domains) {
		t.Fatalf("the limits fix changed more than limits: %+v", after)
	}
}

func TestPolicyFix_AppliesOnlyWhatWasPreviewed(t *testing.T) {
	t.Parallel()
	rt, db, cookie := policyFixSetup(t, policy.RuleRequireLimits, true)
	preview := `{"app":"web","code":"` + policy.CodeLimitsRequired + `"}`
	apply := func(hash string) string {
		return `{"app":"web","code":"` + policy.CodeLimitsRequired + `","dry_run":false,"expected_plan_hash":"` + hash + `"}`
	}
	var seen policyFixResponse
	tmCall(t, rt, cookie, http.MethodPost, policyFixPath, preview, http.StatusOK, &seen)

	svc := policyFixApp(t, db)
	svc.Resources = &store.ServiceResources{MemoryBytes: 1 << 30}
	if err := db.SaveDesiredService(context.Background(), svc); err != nil {
		t.Fatal(err)
	}
	tmCall(t, rt, cookie, http.MethodPost, policyFixPath, apply(seen.PlanHash), http.StatusConflict, nil)
	if got := policyFixApp(t, db); got.Resources.NanoCPUs != 0 {
		t.Fatalf("a changed plan was applied: %+v", got.Resources)
	}

	tmCall(t, rt, cookie, http.MethodPost, policyFixPath, preview, http.StatusOK, &seen)
	tmCall(t, rt, cookie, http.MethodPost, policyFixPath, apply(seen.PlanHash), http.StatusOK, &seen)
	if !seen.Applied {
		t.Fatalf("the previewed plan was not applied: %+v", seen)
	}
}

func TestPolicyFix_LimitsNeedUsage(t *testing.T) {
	t.Parallel()
	rt, db, cookie := policyFixSetup(t, policy.RuleRequireLimits, false)
	var report complianceReport
	tmCall(t, rt, cookie, http.MethodGet, "/api/v1/deploy-policies/compliance", "", http.StatusOK, &report)
	if len(report.Apps) != 1 || report.Apps[0].Findings[0].Fix == nil || report.Apps[0].Findings[0].Fix.UnavailableReason == "" {
		t.Fatalf("report = %+v", report)
	}
	tmCall(t, rt, cookie, http.MethodPost, policyFixPath, `{"app":"web","code":"`+policy.CodeLimitsRequired+`","dry_run":false}`, http.StatusConflict, nil)
	if got := policyFixApp(t, db); got.Resources != nil {
		t.Fatalf("resources = %+v", got.Resources)
	}
}

func TestPolicyFix_EgressIsLeftToTheOperator(t *testing.T) {
	t.Parallel()
	rt, _, cookie := policyFixSetup(t, policy.RuleRequireEgressPolicy, false)
	var report complianceReport
	tmCall(t, rt, cookie, http.MethodGet, "/api/v1/deploy-policies/compliance", "", http.StatusOK, &report)
	if len(report.Apps) != 1 || len(report.Apps[0].Findings) != 1 {
		t.Fatalf("report = %+v", report)
	}
	fix := report.Apps[0].Findings[0].Fix
	if fix == nil || fix.Kind != fixEgressAllowlist || fix.Automatic || fix.UnavailableReason != "" {
		t.Fatalf("fix = %+v", fix)
	}
	tmCall(t, rt, cookie, http.MethodPost, policyFixPath, `{"app":"web","code":"`+policy.CodeEgressUnrestricted+`"}`, http.StatusConflict, nil)
}

func TestPolicyException_AttentionItemNeedsReadAccess(t *testing.T) {
	t.Parallel()
	rt, _, cookie := policyTestSetup(t)
	now := time.Now().UTC()
	body := `{"app":"web","rule":"forbid_latest_tag","reason":"r","expires_at":"` + now.Add(time.Hour).Format(time.RFC3339) + `"}`
	tmCall(t, rt, cookie, http.MethodPost, "/api/v1/deploy-policies/exceptions", body, http.StatusCreated, nil)
	items := func(apps map[string]bool) int {
		ctx := context.WithValue(context.Background(), systemCallerKey{}, systemCaller{apps: apps})
		return len(rt.policyExceptionAttentionItems(httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx), now))
	}
	if got := items(map[string]bool{"web": true}); got != 1 {
		t.Fatalf("items for a reader = %d", got)
	}
	if got := items(map[string]bool{}); got != 0 {
		t.Fatalf("items without access = %d", got)
	}
}
