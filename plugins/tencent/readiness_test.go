package main

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

// probeAnswer serves the calls only readiness makes, plus the probe shapes of shared actions.
func (f *fakeAPI) probeAnswer(w http.ResponseWriter, action string, p map[string]any) bool {
	switch action {
	case "DescribeVpcs":
		ok(w, map[string]any{"VpcSet": []map[string]string{{"VpcId": "vpc-default1"}}})
	case "DescribeSecurityGroups":
		if p["Filters"] != nil {
			return false
		}
		ok(w, map[string]any{"SecurityGroupSet": []any{}})
	case "CreateSecurityGroup":
		if p["GroupName"] != nil {
			return false
		}
		f.errOut(w, "MissingParameter", "GroupName is required")
	case "CreateSecurityGroupPolicies":
		if p["SecurityGroupId"] != sampleGroup {
			return false
		}
		f.errOut(w, "ResourceNotFound", "no such group")
	case "RunInstances":
		if p["DryRun"] != true {
			return false
		}
		ok(w, map[string]any{})
	case "DescribeAccountBalance":
		ok(w, map[string]any{"Balance": 0})
	case "RunCommand":
		f.errOut(w, "MissingParameter", "Content is required")
	default:
		return false
	}
	return true
}

func readiness(t *testing.T, c pluginpb.CloudProviderServiceClient) map[string]*pluginpb.ReadinessCheck {
	t.Helper()
	r, err := c.DescribeReadiness(context.Background(), &pluginpb.DescribeReadinessRequest{Credential: good(), Region: "ap-singapore"})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*pluginpb.ReadinessCheck{}
	for _, ck := range r.GetChecks() {
		if text := ck.GetLabel() + ck.GetDetail(); strings.Contains(text, goodSecret) || strings.Contains(text, goodID) {
			t.Fatalf("check %s carries the credential", ck.GetId())
		}
		out[ck.GetId()] = ck
	}
	return out
}

func TestReadinessProbesCreateNothingAndKeepUnknownUnknown(t *testing.T) {
	f, c := setup(t)
	got := readiness(t, c)
	if len(got) != 4+len(probeSpecs()) {
		t.Fatalf("checks %v", got)
	}
	for id, ck := range got {
		want := stOK
		switch id {
		case checkGroup:
			want = stMissing
		case checkQuota, "probe_create_sg", "probe_run_command":
			want = stUnknown
		}
		if ck.GetState() != want {
			t.Errorf("%s = %v (%s), want %v", id, ck.GetState(), ck.GetDetail(), want)
		}
	}
	if f.creates != 0 || len(f.groups) != 0 || len(f.insts) != 0 {
		t.Fatalf("a probe created something: %d %v", f.creates, f.groups)
	}
	for _, r := range f.actions("RunInstances") {
		if r.p["DryRun"] != true {
			t.Fatal("RunInstances was probed without DryRun")
		}
	}
}

func TestDeniedActionIsNamed(t *testing.T) {
	for action, id := range map[string]string{"TerminateInstances": "probe_terminate_instances", "DescribeAccountBalance": "probe_billing", "RunCommand": "probe_run_command"} {
		f, c := setup(t)
		f.denyPx = action
		ck := readiness(t, c)[id]
		if ck.GetState() != stBlocked || !strings.Contains(ck.GetDetail(), ":"+action) {
			t.Fatalf("%s: %v %q", id, ck.GetState(), ck.GetDetail())
		}
	}
}

func TestPermissionTextPrefersTheNamedActionAndHidesIDs(t *testing.T) {
	msg := "you are not authorized to perform operation (name/cvm:DescribeZones) resource (qcs::cvm:ap-tokyo:uin/100012345678:instance/*) " + goodSecret
	got := permissionText(creds{SecretID: goodID, SecretKey: goodSecret}, apiErr{Code: "UnauthorizedOperation", Message: msg}, svcCVM, "RunInstances")
	if !strings.Contains(got, "cvm:DescribeZones") || !strings.Contains(got, "QcloudCVMFullAccess") || strings.Contains(got, "100012345678") || strings.Contains(got, goodSecret) {
		t.Fatal(got)
	}
}

func TestClassifyProbeNeverGuessesEnabled(t *testing.T) {
	answer := func(body string) reply { return reply{code: 200, body: []byte(`{"Response":` + body + `}`)} }
	cases := []struct {
		kind probeKind
		r    reply
		err  error
		want pluginpb.ReadinessState
	}{
		{probeDryRun, answer(`{"InstanceIdSet":["ins-real0001"]}`), nil, stUnknown},
		{probeDryRun, answer(`{"Error":{"Code":"InvalidImageId.NotFound"}}`), nil, stUnknown},
		{probeMissingID, answer(`{}`), nil, stUnknown},
		{probeDenialOnly, answer(`{}`), nil, stUnknown},
		{probeRead, answer(`{"Error":{"Code":"OperationDenied"}}`), nil, stUnknown},
		{probeRead, reply{code: 200, body: []byte("nonsense")}, nil, stUnknown},
		{probeRead, reply{}, status.Error(codes.DeadlineExceeded, "slow"), stUnknown},
		{probeRead, answer(`{"Error":{"Code":"AuthFailure.UnauthorizedOperation"}}`), nil, stBlocked},
	}
	for i, tc := range cases {
		if got := classifyProbe(creds{}, probeSpec{kind: tc.kind}, tc.r, tc.err).GetState(); got != tc.want {
			t.Errorf("case %d: %v, want %v", i, got, tc.want)
		}
	}
}

func TestPrepareCreatesOnlyTheGroupOnce(t *testing.T) {
	f, c := setup(t)
	req := &pluginpb.PrepareAccountRequest{Credential: good(), Region: "ap-singapore", CheckIds: []string{checkGroup, checkQuota}}
	for i, want := range []int{1, 0} {
		r, err := c.PrepareAccount(context.Background(), req)
		if err != nil || len(r.GetResults()[0].GetCreatedIds()) != want {
			t.Fatalf("run %d: %v %v", i, r, err)
		}
	}
	if len(f.groups) != 1 || f.creates != 0 || readiness(t, c)[checkGroup].GetState() != stOK {
		t.Fatalf("groups %v", f.groups)
	}
}
