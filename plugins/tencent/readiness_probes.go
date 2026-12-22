package main

import (
	"context"
	"sync"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

const (
	sampleInstance = "ins-lrprobe0"
	sampleGroup    = "sg-lrprobe0"
	probeUnknown   = "not checked: "
)

// probeKind says which answer proves the permission. No kind can create or delete anything.
type probeKind int

const (
	probeRead       probeKind = iota // a plain read: success proves it
	probeDryRun                      // DryRun=true: success without an instance id proves it
	probeMissingID                   // the target id cannot exist: "not found" proves it
	probeDenialOnly                  // required input left out: it can only show a denial
)

// probeSample is a real zone, type and image, so the price and dry run probes are judged on permission.
type probeSample struct{ zone, typ, image string }

type probeSpec struct {
	id, label       string
	kind            probeKind
	service, action string
	global, sampled bool
	params          func(probeSample) map[string]any
}

func noParams(probeSample) map[string]any { return map[string]any{} }

// runParams is shared by the price inquiry and the dry run.
func runParams(p probeSample) map[string]any {
	return map[string]any{
		"Placement": placement(p.zone), "ImageId": p.image, "InstanceType": p.typ, "InstanceChargeType": "POSTPAID_BY_HOUR",
		"InstanceCount": 1, "SystemDisk": map[string]any{"DiskType": diskType, "DiskSize": sysDiskGB}, "InternetAccessible": internetParams(),
	}
}

func oneRow(probeSample) map[string]any { return map[string]any{"Limit": "1"} }

// probeSpecs is the fixed, ordered list of permission probes.
func probeSpecs() []probeSpec {
	return []probeSpec{
		{id: "probe_run_instances", label: "Permission cvm:RunInstances", kind: probeDryRun, service: svcCVM, action: "RunInstances", sampled: true, params: func(p probeSample) map[string]any {
			m := runParams(p)
			m["DryRun"] = true
			return m
		}},
		{id: "probe_terminate_instances", label: "Permission cvm:TerminateInstances", kind: probeMissingID, service: svcCVM, action: "TerminateInstances", params: func(probeSample) map[string]any {
			return map[string]any{"InstanceIds": []string{sampleInstance}}
		}},
		{id: "probe_vpc_read", label: "Permission vpc:DescribeVpcs", service: svcVPC, action: "DescribeVpcs", params: oneRow},
		{id: "probe_sg_read", label: "Permission vpc:DescribeSecurityGroups", service: svcVPC, action: "DescribeSecurityGroups", params: oneRow},
		{id: "probe_create_sg", label: "Permission vpc:CreateSecurityGroup", kind: probeDenialOnly, service: svcVPC, action: "CreateSecurityGroup", params: noParams},
		{id: "probe_sg_rules", label: "Permission vpc:CreateSecurityGroupPolicies", kind: probeMissingID, service: svcVPC, action: "CreateSecurityGroupPolicies", params: func(probeSample) map[string]any {
			return map[string]any{"SecurityGroupId": sampleGroup, "SecurityGroupPolicySet": map[string]any{
				"Ingress": []policy{{Protocol: "TCP", Port: "443", CidrBlock: "10.254.0.0/16", Action: "ACCEPT", PolicyDescription: "Levelrail"}},
			}}
		}},
		{id: "probe_sizes", label: "Permission cvm:DescribeInstanceTypeConfigs", service: svcCVM, action: "DescribeInstanceTypeConfigs", params: noParams},
		{id: "probe_price", label: "Permission cvm:InquiryPriceRunInstances", service: svcCVM, action: "InquiryPriceRunInstances", sampled: true, params: runParams},
		{id: "probe_billing", label: "Permission finance:DescribeAccountBalance", service: svcBilling, action: "DescribeAccountBalance", global: true, params: noParams},
		{id: "probe_run_command", label: "Permission tat:RunCommand", kind: probeDenialOnly, service: svcTAT, action: "RunCommand", params: noParams},
	}
}

// denied is stricter than permCode: OperationDenied often means a resource state, not a missing grant.
func denied(r reply, code string) bool {
	return code == "AuthFailure.UnauthorizedOperation" || permPrefix(code) || r.code == 403
}

// classifyProbe turns one reply into a check. Only a denial is blocked and only the proof the kind
// asks for is ok, so a timeout, throttling or odd answer stays unknown.
func classifyProbe(c creds, p probeSpec, r reply, err error) *pluginpb.ReadinessCheck {
	ck := &pluginpb.ReadinessCheck{Id: p.id, Label: p.label, State: stUnknown, Fix: fxNone, Detail: probeUnknown + "the answer did not decide it"}
	if err != nil {
		switch status.Code(err) {
		case codes.DeadlineExceeded, codes.Canceled:
			ck.Detail = probeUnknown + "the call timed out"
		default:
			ck.Detail = probeUnknown + "the call failed"
		}
		return ck
	}
	e := errOf(r)
	var body struct {
		IDs []string `json:"InstanceIdSet"`
	}
	switch {
	case denied(r, e.Code):
		ck.State, ck.Detail = stBlocked, permissionText(c, e, p.service, p.action)
	case p.kind == probeRead && r.ok() && decode(r, &body) == nil:
		ck.State, ck.Detail = stOK, "Allowed"
	case p.kind == probeDryRun && r.ok() && decode(r, &body) == nil && len(body.IDs) == 0:
		ck.State, ck.Detail = stOK, "Allowed (checked with a dry run, nothing was created)"
	case p.kind == probeMissingID && !r.ok() && notFound(e.Code):
		ck.State, ck.Detail = stOK, "Allowed (the sample id was refused after the permission check)"
	case p.kind == probeDenialOnly:
		ck.Detail = probeUnknown + "Tencent Cloud has no dry run for this action"
	}
	return ck
}

// probeSample picks the smallest type and the best image. ok is false when a read fails or finds nothing.
func (s *service) probeSample(ctx context.Context, c creds, region string) (probeSample, bool) {
	types, err := s.typeConfigs(ctx, c, region)
	if err != nil || len(types) == 0 {
		return probeSample{}, false
	}
	imgs, err := s.systemImages(ctx, c, region)
	if err != nil || len(imgs) == 0 {
		return probeSample{}, false
	}
	return probeSample{zone: types[0].Zone, typ: types[0].Type, image: imgs[0].Id}, true
}

// runProbes runs every probe once, concurrently, and keeps the fixed order of probeSpecs.
func (s *service) runProbes(ctx context.Context, c creds, region string) []*pluginpb.ReadinessCheck {
	sample, haveSample := s.probeSample(ctx, c, region)
	specs := probeSpecs()
	out := make([]*pluginpb.ReadinessCheck, len(specs))
	var wg sync.WaitGroup
	for i, p := range specs {
		if p.sampled && !haveSample {
			out[i] = &pluginpb.ReadinessCheck{Id: p.id, Label: p.label, State: stUnknown, Fix: fxNone, Detail: probeUnknown + "no size or image to test with"}
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			at := region
			if p.global {
				at = ""
			}
			r, err := s.cl.call(ctx, c, p.service, at, p.action, p.params(sample), false)
			out[i] = classifyProbe(c, p, r, err)
		}()
	}
	wg.Wait()
	return out
}
