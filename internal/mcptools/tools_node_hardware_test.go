package mcptools

import (
	"context"
	"testing"
)

func TestMergedStatusToolsRejectBadInput(t *testing.T) {
	ctx := context.Background()
	for _, in := range []nodeHardwareInput{
		{Section: "gpu"},
		{NodeID: "n1", Section: "nope"},
	} {
		if _, err := nodeHardware(ctx, nil, in); err == nil {
			t.Errorf("nodeHardware(%+v) returned no error", in)
		}
	}
	for _, in := range []homelabInput{{Source: "bmc"}, {Source: "nope"}} {
		if _, err := homelabStatus(ctx, nil, in); err == nil {
			t.Errorf("homelabStatus(%+v) returned no error", in)
		}
	}
}
