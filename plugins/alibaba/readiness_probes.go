package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"sync"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
	"github.com/glincker/levelrail/plugins/internal/pluginkit"
)

const (
	bssVersion   = "2017-12-14"
	bssBaseURL   = "https://business.ap-southeast-1.aliyuncs.com"
	sampleID     = "levelrailprobe"
	dryRunCode   = "DryRunOperation"
	sampleSize   = "ecs.g6.large"
	sampleCIDR   = "10.254.0.0/16"
	sampleImage  = "ubuntu_24_04_x64_20G_alibase_20240101.vhd"
	probeUnknown = "not checked: "
	labelPrefix  = "Permission "
)

// probeSpec is one permission probe. dry probes carry DryRun=true and can never create anything.
// A DryRunOperation answer, or a lookup of a sample id that does not exist, means the call passed authorization.
type probeSpec struct {
	id, label string
	dry       bool
	send      func(ctx context.Context, s *service, c creds, region string, q url.Values) (reply, error)
	params    func() url.Values
}

func ecsSend(action string) func(context.Context, *service, creds, string, url.Values) (reply, error) {
	return func(ctx context.Context, s *service, c creds, region string, q url.Values) (reply, error) {
		return s.cl.call(ctx, c, region, action, q, false)
	}
}

func vpcSend(action string) func(context.Context, *service, creds, string, url.Values) (reply, error) {
	return func(ctx context.Context, s *service, c creds, region string, q url.Values) (reply, error) {
		return s.cl.vpcCall(ctx, c, region, action, q, false)
	}
}

func bssSend(ctx context.Context, s *service, c creds, _ string, q url.Values) (reply, error) {
	sc, tok, err := s.cl.signer(ctx, c)
	if err != nil {
		return reply{}, err
	}
	base := s.cl.base
	if base == "" {
		base = bssBaseURL
	}
	return s.cl.send(ctx, sc, tok, base, bssVersion, "", "QueryAccountBalance", q, false)
}

// probeSpecs is the fixed, ordered list. Reads are plain reads, writes are DryRun or a lookup of an id that cannot exist.
// RunCommand has no DryRun parameter, so it only ever targets the sample id.
func probeSpecs() []probeSpec {
	return []probeSpec{
		{id: "probe_run_instances", label: "Permission ecs:RunInstances", dry: true, send: ecsSend("RunInstances"), params: func() url.Values {
			return url.Values{"DryRun": {"true"}, "ImageId": {sampleImage}, "InstanceType": {sampleSize}, "SecurityGroupId": {"sg-" + sampleID}, "VSwitchId": {"vsw-" + sampleID}, "Amount": {"1"}}
		}},
		{id: "probe_delete_instance", label: "Permission ecs:DeleteInstance", send: ecsSend("DeleteInstance"), params: func() url.Values {
			return url.Values{"InstanceId": {"i-" + sampleID}}
		}},
		{id: "probe_create_vpc", label: "Permission vpc:CreateVpc", dry: true, send: vpcSend("CreateVpc"), params: func() url.Values {
			return url.Values{"DryRun": {"true"}, "CidrBlock": {sampleCIDR}}
		}},
		{id: "probe_vpc_read", label: "Permission vpc:DescribeVpcs", send: vpcSend("DescribeVpcs"), params: func() url.Values { return url.Values{"PageSize": {"1"}} }},
		{id: "probe_sg_read", label: "Permission ecs:DescribeSecurityGroups", send: ecsSend("DescribeSecurityGroups"), params: func() url.Values { return url.Values{"PageSize": {"1"}} }},
		{id: "probe_sizes", label: "Permission ecs:DescribeInstanceTypes", send: ecsSend("DescribeInstanceTypes"), params: func() url.Values { return url.Values{"MaxResults": {"1"}} }},
		{id: "probe_price", label: "Permission ecs:DescribePrice", send: ecsSend("DescribePrice"), params: func() url.Values {
			return url.Values{"ResourceType": {"instance"}, "InstanceType": {sampleSize}, "SystemDisk.Category": {"cloud_essd"}}
		}},
		{id: "probe_billing", label: "Permission bss:DescribeAcccount", send: bssSend, params: func() url.Values { return url.Values{} }},
		{id: "probe_run_command", label: "Permission ecs:RunCommand", send: ecsSend("RunCommand"), params: func() url.Values {
			return url.Values{"Type": {"RunShellScript"}, "CommandContent": {"true"}, "InstanceId.1": {"i-" + sampleID}}
		}},
	}
}

// classifyProbe turns one reply into a check. Only a permission failure is blocked, and a probe that could
// not be decided (timeout, throttling, odd answer) is unknown, so one bad call never fails the whole answer.
func classifyProbe(c creds, p probeSpec, r reply, err error) *pluginpb.ReadinessCheck {
	ck := &pluginpb.ReadinessCheck{Id: p.id, Label: p.label, Fix: fxNone}
	if err != nil {
		switch status.Code(err) {
		case codes.PermissionDenied:
			ck.State, ck.Detail = stBlocked, status.Convert(err).Message()
		case codes.DeadlineExceeded, codes.Canceled:
			ck.State, ck.Detail = stUnknown, probeUnknown+"the call timed out"
		default:
			ck.State, ck.Detail = stUnknown, probeUnknown+"the call failed"
		}
		return ck
	}
	e := errOf(r)
	switch {
	case authCode(e.Code):
		ck.State, ck.Detail = stUnknown, probeUnknown+"the key itself was refused"
	case e.Code == dryRunCode:
		ck.State, ck.Detail = stOK, "Allowed (checked with a dry run, nothing was created)"
	case permissionCode(e.Code) || r.code == 403:
		// Some services, billing among them, deny without naming the action, so the probe supplies it.
		if !actionShape.MatchString(e.Message) {
			e.Message = "missing " + strings.TrimPrefix(p.label, labelPrefix)
		}
		ck.State, ck.Detail = stBlocked, permissionText(c, e)
	case okCode(r.code) && !p.dry && !declined(r):
		ck.State, ck.Detail = stOK, "Allowed"
	case notFound(e.Code) && (p.dry || p.id == "probe_delete_instance" || p.id == "probe_price" || p.id == "probe_run_command"):
		ck.State, ck.Detail = stOK, "Allowed (the sample id was refused after the permission check)"
	default:
		ck.State, ck.Detail = stUnknown, probeUnknown+"the answer did not decide it"
		if codeShape.MatchString(e.Code) {
			ck.Detail += " (" + pluginkit.Redact(e.Code, c.secrets()...) + ")"
		}
	}
	return ck
}

// declined spots a billing refusal carried inside a 200 answer.
func declined(r reply) bool {
	var body struct {
		Success *bool `json:"Success"`
	}
	return json.Unmarshal(r.body, &body) == nil && body.Success != nil && !*body.Success
}

// runProbes runs every probe once, concurrently, and keeps the fixed order of probeSpecs.
func (s *service) runProbes(ctx context.Context, c creds, region string) []*pluginpb.ReadinessCheck {
	specs := probeSpecs()
	out := make([]*pluginpb.ReadinessCheck, len(specs))
	var wg sync.WaitGroup
	for i, p := range specs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := p.send(ctx, s, c, region, p.params())
			if err != nil && ctx.Err() != nil && !errors.Is(err, context.Canceled) {
				err = status.FromContextError(ctx.Err()).Err()
			}
			out[i] = classifyProbe(c, p, r, err)
		}()
	}
	wg.Wait()
	return out
}
