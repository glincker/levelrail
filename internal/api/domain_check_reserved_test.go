package api

import (
	"context"
	"net/http"
	"testing"
)

// A reserved name can never resolve, so checking it must not wait on DNS timeouts.
func TestDomainDNSCheck_ReservedNameAsksNoResolver(t *testing.T) {
	rt, db := newTestRouterWithLookupHost(t, "203.0.113.10", func(_ context.Context, host string) ([]string, error) {
		t.Errorf("system resolver asked for %q", host)
		return nil, context.DeadlineExceeded
	})
	rt.detectPublicIPs = func(context.Context) []string { return nil }
	rt.publicLookup = func(_ context.Context, host string) []resolverResult {
		t.Errorf("public resolvers asked for %q", host)
		return nil
	}
	seedAppWithDomains(t, db, "app.stress.invalid")

	code, got := dnsCheckCall(t, rt, loginTestSession(t, rt, db), http.MethodPost, "app.stress.invalid")
	if code != http.StatusOK || got.Status != domainCheckStatusNotResolving {
		t.Fatalf("code = %d status = %q", code, got.Status)
	}
}
