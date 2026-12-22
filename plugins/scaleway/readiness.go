package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sync"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

const (
	checkCredential = "credential_valid" //nolint:gosec // a check id, not a credential
	billingPath     = "/billing/v2beta1/consumptions"
	setInstances    = "InstancesFullAccess"
	setBilling      = "BillingReadOnly"
	setBlock        = "BlockStorageFullAccess"

	stOK      = pluginpb.ReadinessState_READINESS_STATE_OK
	stBlocked = pluginpb.ReadinessState_READINESS_STATE_BLOCKED
	stUnknown = pluginpb.ReadinessState_READINESS_STATE_UNKNOWN
	fxNone    = pluginpb.ReadinessFix_READINESS_FIX_NONE
)

// wordShape limits which parts of a denial body may be echoed back.
var wordShape = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

// probeSpec is one GET probe. No write is probed: Scaleway has no dry run.
type probeSpec struct {
	id, set, path string
	q             url.Values
}

func probeSpecs(c creds, zone string) []probeSpec {
	one := url.Values{"per_page": {"1"}}
	owned := url.Values{"project": {c.ProjectID}, "per_page": {"1"}}
	return []probeSpec{
		{"probe_instance_read", setInstances, instPath(zone, "/servers"), owned},
		{"probe_group_read", setInstances, instPath(zone, "/security_groups"), owned},
		{"probe_sizes", setInstances, instPath(zone, "/products/servers"), one},
		{"probe_price", setInstances, catalogPath, url.Values{"page": {"1"}, "page_size": {"1"}}},
		{"probe_block_read", setBlock, blockPath(zone, "/volumes"), url.Values{"project_id": {c.ProjectID}, "page_size": {"1"}}},
		{"probe_billing", setBilling, billingPath, url.Values{"project_id": {c.ProjectID}, "page_size": {"1"}}},
	}
}

// deniedText names the permission set to add, plus the action and resource Scaleway reports.
func deniedText(set string, body []byte) string {
	var e struct {
		Details []struct {
			Action   string `json:"action"`
			Resource string `json:"resource"`
		} `json:"details"`
	}
	_ = json.Unmarshal(body, &e)
	out := "Not permitted: missing " + set
	if len(e.Details) > 0 {
		d := e.Details[0]
		if wordShape.MatchString(d.Action) && wordShape.MatchString(d.Resource) {
			out += " (" + d.Action + " " + d.Resource + ")"
		}
	}
	return out + ". Add it to the policy of this API key"
}

// classifyProbe blocks only on a 403. Anything else that is not a success stays unknown.
func classifyProbe(p probeSpec, r reply, err error) *pluginpb.ReadinessCheck {
	ck := &pluginpb.ReadinessCheck{Id: p.id, Label: "Permission " + p.set, Fix: fxNone, State: stUnknown}
	switch {
	case err != nil:
		ck.Detail = "not checked: the call failed"
	case r.code == http.StatusForbidden:
		ck.State, ck.Detail = stBlocked, deniedText(p.set, r.body)
	case okCode(r.code):
		ck.State, ck.Detail = stOK, "Allowed"
	default:
		ck.Detail = "not checked: the answer did not decide it"
	}
	return ck
}

// DescribeReadiness reports the key, then one read probe per permission in a fixed order.
func (s *service) DescribeReadiness(ctx context.Context, in *pluginpb.DescribeReadinessRequest) (*pluginpb.DescribeReadinessResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	zone := in.GetRegion()
	if err := zoneOK(zone); err != nil {
		return nil, err
	}
	specs := probeSpecs(c, zone)
	replies := make([]reply, len(specs))
	errs := make([]error, len(specs))
	var wg sync.WaitGroup
	for i, p := range specs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			replies[i], errs[i] = s.cl.call(ctx, c, http.MethodGet, p.path, p.q, nil, false)
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, status.FromContextError(ctx.Err()).Err()
	}
	// A 403 still proves the key is real, so only a 401 fails the credential itself.
	cred := &pluginpb.ReadinessCheck{Id: checkCredential, Label: "API key works", Fix: fxNone, State: stOK, Detail: "Scaleway accepted the key"}
	switch first := replies[0]; {
	case errs[0] != nil:
		return nil, errs[0]
	case first.code == http.StatusUnauthorized:
		cred.State, cred.Detail = stBlocked, "Scaleway rejected the credential"
		return &pluginpb.DescribeReadinessResponse{Checks: []*pluginpb.ReadinessCheck{cred}}, nil
	case !okCode(first.code) && first.code != http.StatusForbidden:
		return nil, fail(c, first)
	}
	out := []*pluginpb.ReadinessCheck{cred}
	for i, p := range specs {
		out = append(out, classifyProbe(p, replies[i], errs[i]))
	}
	return &pluginpb.DescribeReadinessResponse{Checks: out}, nil
}

// PrepareAccount creates nothing: no check here is preparable, so known ids answer unknown.
func (s *service) PrepareAccount(_ context.Context, in *pluginpb.PrepareAccountRequest) (*pluginpb.PrepareAccountResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if err := zoneOK(in.GetRegion()); err != nil {
		return nil, err
	}
	known := []string{checkCredential}
	for _, p := range probeSpecs(c, in.GetRegion()) {
		known = append(known, p.id)
	}
	var out []*pluginpb.PrepareCheckResult
	for _, id := range in.GetCheckIds() {
		if !slices.Contains(known, id) {
			return nil, status.Error(codes.InvalidArgument, "unknown check id")
		}
		out = append(out, &pluginpb.PrepareCheckResult{CheckId: id, State: stUnknown, Detail: "this check cannot be prepared"})
	}
	return &pluginpb.PrepareAccountResponse{Results: out}, nil
}
