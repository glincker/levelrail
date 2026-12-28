package cloudconn

import (
	"context"
	"testing"
)

func TestPlanReverseDNSMatchesForwardAndReverse(t *testing.T) {
	rows := PlanReverseDNS(context.Background(), "Mail.Example.com.", []string{"203.0.113.5", "bad"}, nil,
		func(context.Context, string) ([]string, error) { return []string{"mail.example.com."}, nil },
		func(context.Context, string) ([]string, error) { return []string{"203.0.113.5"}, nil })
	if len(rows) != 1 || !rows[0].Matches || !rows[0].ForwardOK || rows[0].ServerID != "" {
		t.Fatalf("rows = %+v", rows)
	}
}
