package awshub

import (
	"context"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	r53types "github.com/aws/aws-sdk-go-v2/service/route53/types"
)

type fakeEC2 struct{ pages int }

func (f *fakeEC2) DescribeInstances(_ context.Context, in *ec2.DescribeInstancesInput, _ ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error) {
	inst := ec2types.Instance{
		InstanceId: aws.String("i-1"), InstanceType: ec2types.InstanceTypeT3Micro, PublicIpAddress: aws.String("203.0.113.5"),
		PrivateIpAddress: aws.String("10.0.0.5"), LaunchTime: aws.Time(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)),
		State: &ec2types.InstanceState{Name: ec2types.InstanceStateNameRunning}, Tags: []ec2types.Tag{{Key: aws.String("Name"), Value: aws.String("web")}},
	}
	f.pages++
	out := &ec2.DescribeInstancesOutput{Reservations: []ec2types.Reservation{{Instances: []ec2types.Instance{inst}}}}
	if in.NextToken == nil {
		out.NextToken = aws.String("more")
	}
	return out, nil
}

func (*fakeEC2) DescribeSecurityGroups(context.Context, *ec2.DescribeSecurityGroupsInput, ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupsOutput, error) {
	return &ec2.DescribeSecurityGroupsOutput{SecurityGroups: []ec2types.SecurityGroup{
		{GroupId: aws.String("sg-1"), GroupName: aws.String("web"), IpPermissions: make([]ec2types.IpPermission, 3)},
	}}, nil
}

func (*fakeEC2) DescribeVpcs(context.Context, *ec2.DescribeVpcsInput, ...func(*ec2.Options)) (*ec2.DescribeVpcsOutput, error) {
	return &ec2.DescribeVpcsOutput{Vpcs: []ec2types.Vpc{{VpcId: aws.String("vpc-1"), CidrBlock: aws.String("10.0.0.0/16"), State: ec2types.VpcStateAvailable, IsDefault: aws.Bool(true)}}}, nil
}

type fakeR53 struct{}

func (fakeR53) ListHostedZones(context.Context, *route53.ListHostedZonesInput, ...func(*route53.Options)) (*route53.ListHostedZonesOutput, error) {
	return &route53.ListHostedZonesOutput{HostedZones: []r53types.HostedZone{
		{Id: aws.String("/hostedzone/Z1"), Name: aws.String("example.com."), ResourceRecordSetCount: aws.Int64(7)},
	}}, nil
}

func TestFetchMapsEveryKind(t *testing.T) {
	ctx := context.Background()
	e := &fakeEC2{}
	inst, err := Fetch(ctx, e, fakeR53{}, KindInstances, "eu-west-1")
	if err != nil || len(inst) != 2 || e.pages != 2 {
		t.Fatalf("instances must follow the next token: %v %d %d", err, len(inst), e.pages)
	}
	if got := inst[0]; got.ID != "i-1" || got.Name != "web" || got.Status != "running" || got.Location != "eu-west-1" ||
		got.Attrs["instance_type"] != "t3.micro" || got.Attrs["public_ip"] != "203.0.113.5" || got.Attrs["private_ip"] != "10.0.0.5" {
		t.Fatalf("instance row: %+v", got)
	}
	sg, _ := Fetch(ctx, e, fakeR53{}, KindSecurityGroups, "eu-west-1")
	if len(sg) != 1 || sg[0].Attrs["rules_in"] != "3" || sg[0].Name != "web" {
		t.Fatalf("security group row: %+v", sg)
	}
	vp, _ := Fetch(ctx, e, fakeR53{}, KindVPCs, "eu-west-1")
	if len(vp) != 1 || vp[0].Attrs["cidr"] != "10.0.0.0/16" || vp[0].Attrs["default"] != "true" {
		t.Fatalf("vpc row: %+v", vp)
	}
	hz, _ := Fetch(ctx, e, fakeR53{}, KindHostedZones, "eu-west-1")
	if len(hz) != 1 || hz[0].Name != "example.com." || hz[0].Attrs["records"] != "7" || hz[0].Location != "global" {
		t.Fatalf("hosted zone row: %+v", hz)
	}
}

func TestFetchStopsAtPageCap(t *testing.T) {
	t.Setenv(envMaxPages, "3")
	e := &endlessEC2{}
	rows, err := Fetch(context.Background(), e, fakeR53{}, KindInstances, "us-east-1")
	if err != nil || e.calls != 3 || len(rows) != 3 {
		t.Fatalf("cap not applied: err=%v calls=%d rows=%d", err, e.calls, len(rows))
	}
}

type endlessEC2 struct {
	fakeEC2
	calls int
}

func (f *endlessEC2) DescribeInstances(ctx context.Context, _ *ec2.DescribeInstancesInput, o ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error) {
	f.calls++
	out, err := f.fakeEC2.DescribeInstances(ctx, &ec2.DescribeInstancesInput{NextToken: aws.String("x")}, o...)
	out.NextToken = aws.String("more")
	return out, err
}
