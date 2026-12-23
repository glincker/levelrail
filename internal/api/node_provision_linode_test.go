package api

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/provision"
)

func TestLinodeProvider_KnownAndSizeRegionGuard(t *testing.T) {
	if !methodAllowed("linode", methodAPIToken) || nodeProviderTestPermissions["linode"] == "" {
		t.Fatal("linode must be connectable by api token with a permission hint")
	}
	if !strings.Contains(unknownNodeProviderMessage(), "linode") {
		t.Error("linode missing from the provider list")
	}
	rt := &Router{}
	fake := &fakeNodeProvisioner{sizes: []provision.Size{
		{ID: "g6-nanode-1", PriceMonthly: "5.00", Currency: "USD", Regions: []string{"us-east", "eu-west"}},
	}}
	if msg := rt.checkProvisionSizeRegion(context.Background(), fake, "ap-south", "g6-nanode-1"); !strings.Contains(msg, "not available in region ap-south") {
		t.Errorf("size outside region must be refused, got %q", msg)
	}
	if msg := rt.checkProvisionSizeRegion(context.Background(), fake, "us-east", "g6-nanode-1"); msg != "" {
		t.Errorf("size in region refused: %q", msg)
	}
}
