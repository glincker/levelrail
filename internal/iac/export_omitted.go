package iac

import (
	"context"
	"encoding/json"
	"fmt"
)

// omittedKind is a list the documents cannot express. rootOnly lists answer
// other callers with a partial result, which must not read as a count.
type omittedKind struct {
	name     string
	path     string
	rootOnly bool
}

var omittedKinds = []omittedKind{
	{name: "status page components", path: "/api/v1/status-page/components"},
	{name: "external apps", path: "/api/v1/external-apps", rootOnly: true},
	{name: "users", path: "/api/v1/users", rootOnly: true},
	{name: "on-call schedules", path: "/api/v1/oncall/schedules"},
	{name: "alert silences", path: "/api/v1/alert-silences", rootOnly: true},
	{name: "outgoing event webhooks", path: "/api/v1/event-webhooks", rootOnly: true},
	{name: "ingress firewall rules", path: "/api/v1/firewall/edge/rules", rootOnly: true},
}

// omitted warns about what a full export does not carry. Only counts are
// written, never names or configuration.
func (e *exporter) omitted(ctx context.Context, l loader) {
	// ref: 0e8e67563705
	var nodes json.RawMessage
	instanceWide := !IsDenied(l.get(ctx, "/api/v1/nodes", &nodes))
	for _, k := range omittedKinds {
		n, err := 0, error(nil)
		if !k.rootOnly || instanceWide {
			n, err = countListed(ctx, l, k.path)
		}
		switch {
		case IsNotFound(err) || IsUnavailable(err):
		case err != nil || (k.rootOnly && !instanceWide):
			e.warns = append(e.warns, fmt.Sprintf("%s are not exported; how many exist is unknown", k.name))
		case n > 0:
			e.warns = append(e.warns, fmt.Sprintf("%s are not exported: %d on this install", k.name, n))
		}
	}
}

// countListed counts a bare array.
func countListed(ctx context.Context, l loader, path string) (int, error) {
	var raw json.RawMessage
	if err := l.get(ctx, path, &raw); err != nil {
		return 0, err
	}
	if len(raw) == 0 {
		return 0, nil
	}
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		return 0, fmt.Errorf("decode %s: %w", path, err)
	}
	return len(list), nil
}
