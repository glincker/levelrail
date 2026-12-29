package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/functions"
	"github.com/glincker/levelrail/internal/store"
)

func TestFunctionInvocationRetryNeedsDeployOnFunction(t *testing.T) {
	rt, db := newTestRouter(t)
	bootstrapTestAdmin(t, db)
	ctx := context.Background()
	WithFunctionTriggers(db, functions.TriggerConfigFromEnv(func(string) (string, bool) { return "", false }), nil)(rt)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "fn", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := db.EnqueueFunctionInvocation(ctx, store.FunctionInvocation{ID: "inv_dead", Function: "fn", Source: "api",
		Method: http.MethodPost, Path: "/", MaxAttempts: 1, NextAttemptAt: now, CreatedAt: now}, 0); err != nil {
		t.Fatal(err)
	}
	if err := db.SettleFunctionInvocation(ctx, "inv_dead", store.FunctionInvocationDead, now, 500, "boom", now); err != nil {
		t.Fatal(err)
	}
	u := storeUserWithAbilitiesForTest(t, db, "fn-denied@example.com", []string{AbilityRead, AbilityDeploy})
	attachTestPolicy(t, db, "deny-fn", "Deny", AbilityDeploy, "app:fn", store.PrincipalTypeUser, u.ID)
	cookie := sessionCookieForTest(t, rt, u.ID)
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/function-invocations/inv_dead/retry"},
		{http.MethodDelete, "/api/v1/function-invocations/inv_dead"},
	} {
		if code, body := teamDo(t, rt, tc.method, tc.path, "", withCookie(cookie)); code != http.StatusNotFound {
			t.Errorf("%s %s = %d %s, want 404", tc.method, tc.path, code, body)
		}
	}
	inv, err := db.GetFunctionInvocation(ctx, "inv_dead")
	if err != nil || inv.Status != store.FunctionInvocationDead {
		t.Fatalf("invocation = %+v, %v; want still dead", inv, err)
	}
}
