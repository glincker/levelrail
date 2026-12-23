package main

import (
	"context"
	"net/url"
	"slices"
	"sort"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

const (
	checkCredential = "credential_valid" //nolint:gosec // a check id, not a credential
	checkVpc        = "vpc_exists"
	checkVSwitch    = "vswitch_in_zone"
	checkGroup      = "security_group"
	checkQuota      = "default_quota"
	maxPrepZones    = 4
)

var preparable = []string{checkVpc, checkVSwitch, checkGroup}

const (
	stOK      = pluginpb.ReadinessState_READINESS_STATE_OK
	stMissing = pluginpb.ReadinessState_READINESS_STATE_MISSING
	stBlocked = pluginpb.ReadinessState_READINESS_STATE_BLOCKED
	stUnknown = pluginpb.ReadinessState_READINESS_STATE_UNKNOWN
	fxNone    = pluginpb.ReadinessFix_READINESS_FIX_NONE
	fxPrepare = pluginpb.ReadinessFix_READINESS_FIX_PREPARE
)

// zonesOf lists the available zones of a region, a few at most so the network stays small.
func (s *service) zonesOf(ctx context.Context, c creds, region string) ([]string, error) {
	var body struct {
		Zones flex[struct {
			ID     string `json:"ZoneId"`
			Status string `json:"Status"`
		}] `json:"Zones"`
	}
	if err := s.cl.get(ctx, c, region, "DescribeZones", url.Values{}, &body); err != nil {
		return nil, err
	}
	var ids []string
	for _, z := range body.Zones.Items {
		if z.ID != "" && (z.Status == "" || z.Status == statusAvailable) {
			ids = append(ids, z.ID)
		}
	}
	sort.Strings(ids)
	if len(ids) > maxPrepZones {
		ids = ids[:maxPrepZones]
	}
	return ids, nil
}

// blockedOr maps a permission failure to a blocked check and passes other errors up.
func blockedOr(err error, c *pluginpb.ReadinessCheck, what string) error {
	if status.Code(err) == codes.PermissionDenied {
		c.State, c.Fix, c.Detail = stBlocked, fxNone, "the access key cannot read "+what
		return nil
	}
	return err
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
	cred := &pluginpb.ReadinessCheck{Id: checkCredential, Label: "Access key works", State: stOK, Fix: fxNone, Detail: "The access key can read ECS"}
	v, err := s.ValidateCredential(ctx, &pluginpb.ValidateCredentialRequest{Credential: in.GetCredential()})
	switch {
	case err != nil && status.Code(err) != codes.PermissionDenied && status.Code(err) != codes.InvalidArgument:
		return nil, err
	case err != nil:
		cred.State, cred.Detail = stBlocked, status.Convert(err).Message()
	case !v.GetOk():
		cred.State, cred.Detail = stBlocked, "Alibaba Cloud rejected the access key"
	}
	out := []*pluginpb.ReadinessCheck{cred}
	if cred.State != stOK {
		return &pluginpb.DescribeReadinessResponse{Checks: out}, nil
	}

	vpc := &pluginpb.ReadinessCheck{Id: checkVpc, Label: "Levelrail network (VPC)", State: stOK, Fix: fxNone, Detail: "Found the tagged VPC"}
	vsw := &pluginpb.ReadinessCheck{Id: checkVSwitch, Label: "Subnet in each zone (vSwitch)", Fix: fxNone}
	sg := &pluginpb.ReadinessCheck{Id: checkGroup, Label: "Security group", Fix: fxNone}
	v0, err := s.findVpc(ctx, c, region)
	if err := blockedOr(err, vpc, "VPCs"); err != nil {
		return nil, err
	}
	switch {
	case vpc.State == stBlocked:
		vsw.State, vsw.Detail = stUnknown, "needs the VPC check first"
		sg.State, sg.Detail = stUnknown, "needs the VPC check first"
	case v0.ID == "":
		vpc.State, vpc.Fix, vpc.Detail = stMissing, fxPrepare, "No Levelrail VPC in this region"
		vsw.State, vsw.Fix, vsw.Detail = stMissing, fxPrepare, "No subnets yet"
		sg.State, sg.Fix, sg.Detail = stMissing, fxPrepare, "No security group yet"
	default:
		s.describeInVpc(ctx, c, region, v0.ID, vsw, sg)
	}
	quota := &pluginpb.ReadinessCheck{Id: checkQuota, Label: "Server quota", State: stUnknown, Fix: fxNone, Detail: "Not checked, the console shows the instance quota"}
	out = append(out, vpc, vsw, sg, quota)
	return &pluginpb.DescribeReadinessResponse{Checks: append(out, s.runProbes(ctx, c, region)...)}, nil
}

func (s *service) describeInVpc(ctx context.Context, c creds, region, vpcID string, vsw, sg *pluginpb.ReadinessCheck) {
	zones, err := s.zonesOf(ctx, c, region)
	switch {
	case err != nil || len(zones) == 0:
		vsw.State, vsw.Detail = stUnknown, "could not list zones"
	default:
		have := 0
		for _, z := range zones {
			if v, ferr := s.findVSwitch(ctx, c, region, vpcID, z); ferr == nil && v.ID != "" {
				have++
			}
		}
		if have == len(zones) {
			vsw.State, vsw.Detail = stOK, "Every zone has a subnet"
		} else {
			vsw.State, vsw.Fix, vsw.Detail = stMissing, fxPrepare, "A subnet is missing in some zones"
		}
	}
	var found struct {
		Groups flex[struct {
			ID   string `json:"SecurityGroupId"`
			Name string `json:"SecurityGroupName"`
		}] `json:"SecurityGroups"`
	}
	gerr := s.cl.get(ctx, c, region, "DescribeSecurityGroups", url.Values{"SecurityGroupName": {groupName}, "VpcId": {vpcID}, "PageSize": {"50"}}, &found)
	if gerr != nil {
		sg.State, sg.Detail = stUnknown, "could not read security groups"
		_ = blockedOr(gerr, sg, "security groups")
		return
	}
	for _, g := range found.Groups.Items {
		if g.Name == groupName && g.ID != "" {
			sg.State, sg.Detail = stOK, "Found the Levelrail security group"
			return
		}
	}
	sg.State, sg.Fix, sg.Detail = stMissing, fxPrepare, "No Levelrail security group"
}

// PrepareAccount creates only the tagged, free network pieces: VPC, vSwitches and a security group. It never deletes.
func (s *service) PrepareAccount(ctx context.Context, in *pluginpb.PrepareAccountRequest) (*pluginpb.PrepareAccountResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	region := in.GetRegion()
	if err := regionOK(region); err != nil {
		return nil, err
	}
	ids := in.GetCheckIds()
	for _, id := range ids {
		if !slices.Contains(preparable, id) && id != checkCredential && id != checkQuota {
			return nil, status.Error(codes.InvalidArgument, "unknown check id")
		}
	}
	n := network{}
	vpcReported := false
	var out []*pluginpb.PrepareCheckResult
	for _, id := range ids {
		res := &pluginpb.PrepareCheckResult{CheckId: id, State: stOK}
		if !slices.Contains(preparable, id) {
			res.State, res.Detail = stUnknown, "this check cannot be prepared"
			out = append(out, res)
			continue
		}
		if err := s.ensureVpc(ctx, c, region, nil, &n); err != nil {
			return nil, err
		}
		if n.CreatedVpc && !vpcReported {
			vpcReported = true
			res.CreatedIds = append(res.CreatedIds, n.VpcID)
		}
		switch id {
		case checkVSwitch:
			zones, err := s.zonesOf(ctx, c, region)
			if err != nil {
				return nil, err
			}
			for _, z := range zones {
				n.CreatedVSwitch = false
				if err := s.ensureVSwitch(ctx, c, region, z, nil, &n, n.vpcCidr); err != nil {
					return nil, err
				}
				if n.CreatedVSwitch {
					res.CreatedIds = append(res.CreatedIds, n.VSwitchID)
				}
			}
		case checkGroup:
			gid, created, err := s.ensureGroup(ctx, c, region, groupName, false, n.VpcID, nil)
			if err != nil {
				return nil, err
			}
			if created {
				res.CreatedIds = append(res.CreatedIds, gid)
			}
		}
		out = append(out, res)
	}
	return &pluginpb.PrepareAccountResponse{Results: out}, nil
}
