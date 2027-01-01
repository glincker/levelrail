package apiclient

import (
	"context"
	"net/url"
	"strings"
)

// PolicyOverride accepts deploy policy violations on a compose apply; the server records the reason.
type PolicyOverride struct {
	Reason string
	Codes  []string
}

type policyOverrideKey struct{}

// WithPolicyOverride makes compose deploy, edit, folder upload and clone calls on ctx send the override.
func WithPolicyOverride(ctx context.Context, o PolicyOverride) context.Context {
	// ref: 807aa9359f1e
	return context.WithValue(ctx, policyOverrideKey{}, o)
}

// policyOverridePath adds ctx's override to path, which may already hold a query.
func policyOverridePath(ctx context.Context, path string) string {
	o, ok := ctx.Value(policyOverrideKey{}).(PolicyOverride)
	if !ok {
		return path
	}
	q := url.Values{"override_policy": {"true"}, "override_policy_reason": {o.Reason}}
	if len(o.Codes) > 0 {
		q.Set("override_policy_codes", strings.Join(o.Codes, ","))
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + q.Encode()
}
