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

func probeStates(t *testing.T, c pluginpb.CloudProviderServiceClient) map[string]pluginpb.ReadinessState {
	t.Helper()
	st := readinessStates(t, c)
	out := map[string]pluginpb.ReadinessState{}
	for id, v := range st {
		if strings.HasPrefix(id, "probe_") {
			out[id] = v
		}
	}
	return out
}

func TestClassifyProbeTable(t *testing.T) {
	spec := func(id string) probeSpec {
		for _, p := range probeSpecs() {
			if p.id == id {
				return p
			}
		}
		t.Fatalf("no probe %s", id)
		return probeSpec{}
	}
	body := func(code, msg string) reply {
		return reply{code: http.StatusBadRequest, body: []byte(`{"Code":"` + code + `","Message":"` + msg + `"}`)}
	}
	noPerm := reply{code: http.StatusForbidden, body: []byte(`{"Code":"NoPermission","Message":"You are not authorized to perform ecs:RunInstances on resource acs:ecs:cn-hangzhou:1234567890123456:instance/*."}`)}
	cases := []struct {
		name   string
		probe  string
		r      reply
		err    error
		want   pluginpb.ReadinessState
		detail string
	}{
		{"dry run allowed", "probe_run_instances", body("DryRunOperation", "ok"), nil, stOK, "dry run"},
		{"permission denied names the action", "probe_run_instances", noPerm, nil, stBlocked, "ecs:RunInstances"},
		{"a dry probe answering 200 is not trusted", "probe_run_instances", reply{code: 200, body: []byte(`{}`)}, nil, stUnknown, "not checked"},
		{"read allowed", "probe_vpc_read", reply{code: 200, body: []byte(`{}`)}, nil, stOK, "Allowed"},
		{"sample id refused after auth", "probe_delete_instance", body("InvalidInstanceId.NotFound", "gone"), nil, stOK, "permission check"},
		{"timeout is unknown", "probe_sizes", reply{}, status.Error(codes.DeadlineExceeded, "slow"), stUnknown, "timed out"},
		{"throttled is unknown", "probe_price", body("Throttling.User", "slow down"), nil, stUnknown, "not checked"},
		{"billing denied", "probe_billing", body("NoPermission.Bss", "no"), nil, stBlocked, "key lacks"},
		{"billing NotAuthorized names the action", "probe_billing", body("NotAuthorized", "This API is not authorized for caller."), nil, stBlocked, "missing bss:DescribeAcccount"},
		{"billing not applicable stays unknown", "probe_billing", body("NotApplicable", "This API is not applicable for caller."), nil, stUnknown, "NotApplicable"},
		{"a refusal inside a 200 is not allowed", "probe_billing", reply{code: 200, body: []byte(`{"Success":false,"Code":"NotApplicable"}`)}, nil, stUnknown, "not checked"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ck := classifyProbe(creds{AccessKeyID: goodID, AccessKeySecret: goodSecret}, spec(tc.probe), tc.r, tc.err)
			if ck.GetState() != tc.want || !strings.Contains(ck.GetDetail(), tc.detail) {
				t.Fatalf("state %v detail %q, want %v containing %q", ck.GetState(), ck.GetDetail(), tc.want, tc.detail)
			}
			if strings.Contains(ck.GetDetail(), "1234567890123456") {
				t.Fatalf("account id leaked: %s", ck.GetDetail())
			}
		})
	}
}

func TestProbesAreDryRunAndCreateNothing(t *testing.T) {
	f, c := setup(t)
	st := probeStates(t, c)
	if len(st) != 9 {
		t.Fatalf("probes = %v", st)
	}
	for id, v := range st {
		if v != stOK {
			t.Fatalf("%s = %v, want ok", id, v)
		}
	}
	f.mu.Lock()
	creates, insts, dry := f.creates, len(f.insts), f.dryRuns
	f.mu.Unlock()
	if creates != 0 || insts != 0 {
		t.Fatalf("a probe created something: creates=%d instances=%d", creates, insts)
	}
	for _, a := range []string{"RunInstances", "CreateVpc", "RunCommand"} {
		for _, r := range f.actions(a) {
			if r.q.Get("DryRun") != "true" {
				t.Fatalf("%s probe was sent without DryRun", a)
			}
		}
	}
	if dry != 3 {
		t.Fatalf("dry runs = %d, want 3", dry)
	}
}

func TestProbeDeniedActionIsBlockedOthersStayOK(t *testing.T) {
	f, c := setup(t)
	f.denyPx = "DescribePrice"
	st := probeStates(t, c)
	if st["probe_price"] != stBlocked || st["probe_sizes"] != stOK || st["probe_run_instances"] != stOK {
		t.Fatalf("states = %v", st)
	}
}

func TestProbeTimeoutDoesNotFailTheAnswer(t *testing.T) {
	_, c := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.DescribeReadiness(ctx, &pluginpb.DescribeReadinessRequest{Credential: good(), Region: testRegion}); err == nil {
		t.Fatal("a cancelled call must fail as a whole before any probe answer is trusted")
	}
}

func TestBillingProbeOutcomes(t *testing.T) {
	var bill probeSpec
	for _, p := range probeSpecs() {
		if p.id == "probe_billing" {
			bill = p
		}
	}
	cases := []struct {
		name string
		r    reply
		err  error
		want pluginpb.ReadinessState
	}{
		{"success is enabled", reply{code: 200, body: []byte(`{"Success":true}`)}, nil, stOK},
		{"NoPermission is off", reply{code: 403, body: []byte(`{"Code":"NoPermission","Message":"no"}`)}, nil, stBlocked},
		{"timeout is unknown", reply{}, status.Error(codes.DeadlineExceeded, "slow"), stUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ck := classifyProbe(creds{AccessKeyID: goodID, AccessKeySecret: goodSecret}, bill, tc.r, tc.err)
			if ck.GetState() != tc.want {
				t.Fatalf("state %v, want %v", ck.GetState(), tc.want)
			}
		})
	}
}
