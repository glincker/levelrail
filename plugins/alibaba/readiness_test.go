package main

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

func readinessStates(t *testing.T, c pluginpb.CloudProviderServiceClient) map[string]pluginpb.ReadinessState {
	t.Helper()
	r, err := c.DescribeReadiness(context.Background(), &pluginpb.DescribeReadinessRequest{Credential: good(), Region: testRegion})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]pluginpb.ReadinessState{}
	for _, ck := range r.GetChecks() {
		out[ck.GetId()] = ck.GetState()
		if strings.Contains(ck.GetDetail()+ck.GetLabel(), goodSecret) {
			t.Fatalf("check %s carries the secret", ck.GetId())
		}
	}
	return out
}

func TestReadinessEmptyAccountThenPrepareIsIdempotent(t *testing.T) {
	f, c := setup(t)
	st := readinessStates(t, c)
	if st[checkCredential] != stOK || st[checkVpc] != stMissing || st[checkVSwitch] != stMissing || st[checkGroup] != stMissing || st[checkQuota] != stUnknown {
		t.Fatalf("states = %v", st)
	}
	req := &pluginpb.PrepareAccountRequest{Credential: good(), Region: testRegion, CheckIds: []string{checkVpc, checkVSwitch, checkGroup}}
	first, err := c.PrepareAccount(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	created := 0
	for _, r := range first.GetResults() {
		created += len(r.GetCreatedIds())
	}
	if created != 4 {
		t.Fatalf("created %d resources, want vpc + 2 vswitches + group", created)
	}
	second, err := c.PrepareAccount(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range second.GetResults() {
		if len(r.GetCreatedIds()) != 0 {
			t.Fatalf("second prepare created %v", r.GetCreatedIds())
		}
	}
	f.mu.Lock()
	vpcs, vsws, groups := len(f.net.vpcs), len(f.net.vsws), len(f.groups)
	f.mu.Unlock()
	if vpcs != 1 || vsws != 2 || groups != 1 || realRuns(f) != 0 {
		t.Fatalf("vpc %d vsw %d sg %d", vpcs, vsws, groups)
	}
	for id, s := range readinessStates(t, c) {
		if id != checkQuota && s != stOK {
			t.Fatalf("%s is %v after prepare", id, s)
		}
	}
}

func TestReadinessUnknownCheckIsRefusedBeforeAnyCreate(t *testing.T) {
	f, c := setup(t)
	_, err := c.PrepareAccount(context.Background(), &pluginpb.PrepareAccountRequest{Credential: good(), Region: testRegion, CheckIds: []string{checkVpc, "no_such_check"}})
	f.mu.Lock()
	defer f.mu.Unlock()
	if status.Code(err) != codes.InvalidArgument || len(f.net.vpcs) != 0 {
		t.Fatalf("err = %v, vpcs = %d", err, len(f.net.vpcs))
	}
}

func TestReadinessBadCredentialIsBlocked(t *testing.T) {
	_, c := setup(t)
	r, err := c.DescribeReadiness(context.Background(), &pluginpb.DescribeReadinessRequest{Credential: credJSON(badID, badSecret), Region: testRegion})
	if err != nil || len(r.GetChecks()) != 1 || r.GetChecks()[0].GetState() != stBlocked || strings.Contains(r.GetChecks()[0].GetDetail(), badSecret) {
		t.Fatalf("checks = %v, %v", r.GetChecks(), err)
	}
}

// realRuns counts RunInstances calls that were not dry runs.
func realRuns(f *fakeAPI) int {
	n := 0
	for _, r := range f.actions("RunInstances") {
		if r.q.Get("DryRun") != "true" {
			n++
		}
	}
	return n
}
