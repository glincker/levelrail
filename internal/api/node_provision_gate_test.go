package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/store"
)

func TestProvisionCreatedAtPrecedesCredentialRead(t *testing.T) {
	rt, db, cookie := guardFixture(t, &fakeNodeProvisioner{})
	inner := rt.nodeProvisionerFactory
	var readAt time.Time
	rt.nodeProvisionerFactory = func(provider, token string) (NodeProvisioner, error) {
		time.Sleep(2 * time.Millisecond)
		readAt = time.Now()
		return inner(provider, token)
	}
	if rec := provReq(rt, cookie, t, http.MethodPost, "/api/v1/nodes/provision", createBody("edge-1")); rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	rows, err := db.ListNodeProvisions(context.Background())
	if err != nil || len(rows) != 1 || !rows[0].CreatedAt.Before(readAt) {
		t.Fatalf("a swap after the credential read must be newer than CreatedAt: %+v %v", rows, err)
	}
}

type regionProv struct {
	*fcProv
	regions *[]string
}

func (p regionProv) DescribeReadiness(_ context.Context, region string) ([]plugin.ReadinessCheck, error) {
	*p.regions = append(*p.regions, region)
	return nil, nil
}

type regionHost struct {
	*fcHost
	regions *[]string
}

func (h regionHost) CloudProvisioner(name string, src plugin.CredentialSource) cloudPluginProvisioner {
	h.fcHost.CloudProvisioner(name, src)
	return regionProv{h.prov, h.regions}
}

func TestCreateGateProbesRequestedRegion(t *testing.T) {
	rt, _, _, cookie := fakecloudRouter(t, "tok-api-REGION-5521", 20) //nolint:gosec // fake value
	var probed []string
	rt.cloudPlugins = regionHost{rt.cloudPlugins.(*fcHost), &probed}
	const body = `{"provider":"fakecloud","region":"fc-west-9","size":"fc-medium","name":"edge-1","control_plane_addr":"cp.example.com:9443"}`
	provReq(rt, cookie, t, http.MethodPost, "/api/v1/nodes/provision", body)
	if len(probed) != 1 || probed[0] != "fc-west-9" {
		t.Fatalf("probed %v, want the requested region", probed)
	}
}

func TestSharedSecretAccountDeleteGuardsSiblingBorrowers(t *testing.T) {
	rt, db, mem := newConnectionTargetEnv(t)
	root := testAdminTokenFor(t, db)
	for _, id := range []string{"side", "other"} {
		bindingsMust(t, db.CreateCloudAccount(context.Background(), store.CloudAccount{ID: id, Provider: "aws", DisplayName: id}))
	}
	seedBorrowingTarget(t, db, mem, "nightly", "cloudaccount:other")
	rec := bindingsDo(t, rt, http.MethodDelete, "/api/v1/cloud-accounts/side", root, "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "nightly") {
		t.Fatalf("delete = %d %s, want 409 naming the sibling's borrower", rec.Code, rec.Body.String())
	}
}
