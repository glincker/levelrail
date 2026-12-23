package main

import (
	"context"
	"slices"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

const (
	checkCredential = "credential_valid" //nolint:gosec // a check id, not a credential
	checkDefaultVpc = "default_vpc"
	checkGroup      = "security_group"
	checkQuota      = "default_quota"
	vpcConsoleURL   = "https://console.tencentcloud.com/vpc/vpc"
)

const (
	stOK      = pluginpb.ReadinessState_READINESS_STATE_OK
	stMissing = pluginpb.ReadinessState_READINESS_STATE_MISSING
	stBlocked = pluginpb.ReadinessState_READINESS_STATE_BLOCKED
	stUnknown = pluginpb.ReadinessState_READINESS_STATE_UNKNOWN
	fxNone    = pluginpb.ReadinessFix_READINESS_FIX_NONE
	fxPrepare = pluginpb.ReadinessFix_READINESS_FIX_PREPARE
	fxManual  = pluginpb.ReadinessFix_READINESS_FIX_MANUAL
)

// readFailed marks a check whose read did not answer: blocked when denied, else unknown.
func readFailed(err error, ck *pluginpb.ReadinessCheck, what string) {
	ck.State, ck.Fix, ck.Detail = stUnknown, fxNone, "could not read "+what
	if status.Code(err) == codes.PermissionDenied {
		ck.State, ck.Detail = stBlocked, status.Convert(err).Message()
	}
}

func (s *service) DescribeReadiness(ctx context.Context, in *pluginpb.DescribeReadinessRequest) (*pluginpb.DescribeReadinessResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	region := in.GetRegion()
	if err := regionOK(region); err != nil {
		return nil, err
	}
	cred := &pluginpb.ReadinessCheck{Id: checkCredential, Label: "API key works", State: stOK, Fix: fxNone, Detail: "The API key can read CVM"}
	v, err := s.ValidateCredential(ctx, &pluginpb.ValidateCredentialRequest{Credential: in.GetCredential()})
	switch {
	case err != nil:
		return nil, err
	case !v.GetOk():
		cred.State, cred.Detail = stBlocked, v.GetDetail()
		return &pluginpb.DescribeReadinessResponse{Checks: []*pluginpb.ReadinessCheck{cred}}, nil
	}
	quota := &pluginpb.ReadinessCheck{Id: checkQuota, Label: "Server quota", State: stUnknown, Fix: fxNone, Detail: "Not checked, the console shows the instance quota"}
	out := []*pluginpb.ReadinessCheck{cred, s.describeDefaultVpc(ctx, c, region), s.describeGroup(ctx, c, region), quota}
	return &pluginpb.DescribeReadinessResponse{Checks: append(out, s.runProbes(ctx, c, region)...)}, nil
}

func (s *service) describeDefaultVpc(ctx context.Context, c creds, region string) *pluginpb.ReadinessCheck {
	ck := &pluginpb.ReadinessCheck{Id: checkDefaultVpc, Label: "Default network (VPC)", Fix: fxNone}
	var body struct {
		VpcSet []struct {
			ID string `json:"VpcId"`
		} `json:"VpcSet"`
	}
	q := map[string]any{"Filters": []filter{{"is-default", []string{"true"}}}, "Limit": "1"}
	if err := s.cl.get(ctx, c, svcVPC, region, "DescribeVpcs", q, &body); err != nil {
		readFailed(err, ck, "VPCs")
		return ck
	}
	if len(body.VpcSet) == 0 || body.VpcSet[0].ID == "" {
		ck.State, ck.Fix, ck.ManualUrl, ck.Detail = stMissing, fxManual, vpcConsoleURL, "No default VPC in this region, create one in the console"
		return ck
	}
	ck.State, ck.Detail = stOK, "Found the default VPC"
	return ck
}

func (s *service) describeGroup(ctx context.Context, c creds, region string) *pluginpb.ReadinessCheck {
	ck := &pluginpb.ReadinessCheck{Id: checkGroup, Label: "Security group", Fix: fxNone}
	id, err := s.findGroup(ctx, c, region, groupName)
	switch {
	case err != nil:
		readFailed(err, ck, "security groups")
	case id == "":
		ck.State, ck.Fix, ck.Detail = stMissing, fxPrepare, "No Levelrail security group"
	default:
		ck.State, ck.Detail = stOK, "Found the Levelrail security group"
	}
	return ck
}

// PrepareAccount creates only the free security group servers join. It never deletes.
func (s *service) PrepareAccount(ctx context.Context, in *pluginpb.PrepareAccountRequest) (*pluginpb.PrepareAccountResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	region := in.GetRegion()
	if err := regionOK(region); err != nil {
		return nil, err
	}
	known := []string{checkCredential, checkDefaultVpc, checkGroup, checkQuota}
	ids := in.GetCheckIds()
	for _, id := range ids {
		if !slices.Contains(known, id) {
			return nil, status.Error(codes.InvalidArgument, "unknown check id")
		}
	}
	var out []*pluginpb.PrepareCheckResult
	for _, id := range ids {
		res := &pluginpb.PrepareCheckResult{CheckId: id, State: stOK}
		if id != checkGroup {
			res.State, res.Detail = stUnknown, "this check cannot be prepared"
			out = append(out, res)
			continue
		}
		have, err := s.findGroup(ctx, c, region, groupName)
		if err != nil {
			return nil, err
		}
		// ensureGroup also repairs the rules of a group that already exists.
		gid, err := s.ensureGroup(ctx, c, region, groupName, false)
		if err != nil {
			return nil, err
		}
		if have == "" {
			res.CreatedIds = []string{gid}
		}
		out = append(out, res)
	}
	return &pluginpb.PrepareAccountResponse{Results: out}, nil
}
