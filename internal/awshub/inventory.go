package awshub

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/route53"
)

// Provider is the provider name every AWS row carries.
const Provider = "aws"

// Inventory kinds the hub reads.
const (
	KindInstances      = "instances"
	KindSecurityGroups = "security_groups"
	KindVPCs           = "vpcs"
	KindHostedZones    = "hosted_zones"
)

// Kinds lists the readable kinds in display order.
func Kinds() []string {
	// ref: 4445b363fa19
	return []string{KindInstances, KindSecurityGroups, KindVPCs, KindHostedZones}
}

// ValidKind reports whether kind is one the hub reads.
func ValidKind(kind string) bool { return slices.Contains(Kinds(), kind) }

// Item is one provider-neutral inventory row, shaped like the other hubs. Attrs holds kind facts as text.
type Item struct {
	Provider  string            `json:"provider"`
	Kind      string            `json:"kind"`
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Status    string            `json:"status"`
	Location  string            `json:"location"`
	Labels    map[string]string `json:"labels"`
	CreatedAt string            `json:"created_at"`
	Attrs     map[string]string `json:"attrs"`
}

func tagMap(tags []ec2types.Tag) map[string]string {
	out := make(map[string]string, len(tags))
	for _, t := range tags {
		if k := aws.ToString(t.Key); k != "" {
			out[k] = aws.ToString(t.Value)
		}
	}
	return out
}

func setIf(m map[string]string, k, v string) {
	if v != "" {
		m[k] = v
	}
}

// Fetch reads every row of one kind, stopping at the page cap.
func Fetch(ctx context.Context, e EC2Reader, r Route53Reader, kind, region string) ([]Item, error) {
	switch kind {
	case KindInstances:
		return fetchInstances(ctx, e, region)
	case KindSecurityGroups:
		return fetchSecurityGroups(ctx, e, region)
	case KindVPCs:
		return fetchVPCs(ctx, e, region)
	case KindHostedZones:
		return fetchHostedZones(ctx, r)
	}
	return nil, fmt.Errorf("awshub: unknown kind %q", kind)
}

func fetchInstances(ctx context.Context, e EC2Reader, region string) ([]Item, error) {
	out := []Item{}
	in := &ec2.DescribeInstancesInput{MaxResults: aws.Int32(pageSize32())}
	for range MaxPages() {
		page, err := e.DescribeInstances(ctx, in)
		if err != nil {
			return nil, err
		}
		for _, res := range page.Reservations {
			for _, i := range res.Instances {
				labels := tagMap(i.Tags)
				it := Item{Provider: Provider, Kind: KindInstances, ID: aws.ToString(i.InstanceId), Name: labels["Name"], Location: region, Labels: labels, Attrs: map[string]string{}}
				if i.State != nil {
					it.Status = string(i.State.Name)
				}
				if i.LaunchTime != nil {
					it.CreatedAt = i.LaunchTime.UTC().Format("2006-01-02T15:04:05Z")
				}
				if i.Placement != nil {
					setIf(it.Attrs, "zone", aws.ToString(i.Placement.AvailabilityZone))
				}
				setIf(it.Attrs, "instance_type", string(i.InstanceType))
				setIf(it.Attrs, "public_ip", aws.ToString(i.PublicIpAddress))
				setIf(it.Attrs, "private_ip", aws.ToString(i.PrivateIpAddress))
				setIf(it.Attrs, "vpc_id", aws.ToString(i.VpcId))
				out = append(out, it)
			}
		}
		if page.NextToken == nil {
			break
		}
		in.NextToken = page.NextToken
	}
	return out, nil
}

func fetchSecurityGroups(ctx context.Context, e EC2Reader, region string) ([]Item, error) {
	out := []Item{}
	in := &ec2.DescribeSecurityGroupsInput{MaxResults: aws.Int32(pageSize32())}
	for range MaxPages() {
		page, err := e.DescribeSecurityGroups(ctx, in)
		if err != nil {
			return nil, err
		}
		for _, g := range page.SecurityGroups {
			it := Item{Provider: Provider, Kind: KindSecurityGroups, ID: aws.ToString(g.GroupId), Name: aws.ToString(g.GroupName), Status: "available", Location: region, Labels: tagMap(g.Tags), Attrs: map[string]string{}}
			it.Attrs["rules_in"] = strconv.Itoa(len(g.IpPermissions))
			it.Attrs["rules_out"] = strconv.Itoa(len(g.IpPermissionsEgress))
			setIf(it.Attrs, "vpc_id", aws.ToString(g.VpcId))
			out = append(out, it)
		}
		if page.NextToken == nil {
			break
		}
		in.NextToken = page.NextToken
	}
	return out, nil
}

func fetchVPCs(ctx context.Context, e EC2Reader, region string) ([]Item, error) {
	out := []Item{}
	in := &ec2.DescribeVpcsInput{MaxResults: aws.Int32(pageSize32())}
	for range MaxPages() {
		page, err := e.DescribeVpcs(ctx, in)
		if err != nil {
			return nil, err
		}
		for _, v := range page.Vpcs {
			labels := tagMap(v.Tags)
			it := Item{Provider: Provider, Kind: KindVPCs, ID: aws.ToString(v.VpcId), Name: labels["Name"], Status: string(v.State), Location: region, Labels: labels, Attrs: map[string]string{}}
			setIf(it.Attrs, "cidr", aws.ToString(v.CidrBlock))
			it.Attrs["default"] = strconv.FormatBool(aws.ToBool(v.IsDefault))
			out = append(out, it)
		}
		if page.NextToken == nil {
			break
		}
		in.NextToken = page.NextToken
	}
	return out, nil
}

// Hosted zones are global; the marker pagination of ListHostedZones is followed to the same cap.
func fetchHostedZones(ctx context.Context, r Route53Reader) ([]Item, error) {
	out := []Item{}
	in := &route53.ListHostedZonesInput{MaxItems: aws.Int32(min(pageSize32(), 100))}
	for range MaxPages() {
		page, err := r.ListHostedZones(ctx, in)
		if err != nil {
			return nil, err
		}
		for _, z := range page.HostedZones {
			it := Item{Provider: Provider, Kind: KindHostedZones, ID: aws.ToString(z.Id), Name: aws.ToString(z.Name), Status: "available", Location: "global", Labels: map[string]string{}, Attrs: map[string]string{}}
			it.Attrs["records"] = strconv.FormatInt(aws.ToInt64(z.ResourceRecordSetCount), 10)
			if z.Config != nil {
				it.Attrs["private"] = strconv.FormatBool(z.Config.PrivateZone)
			}
			out = append(out, it)
		}
		if !page.IsTruncated || page.NextMarker == nil {
			break
		}
		in.Marker = page.NextMarker
	}
	return out, nil
}

// PageSize is clamped to 5..1000, so the narrowing cannot overflow.
func pageSize32() int32 { return int32(PageSize()) } //nolint:gosec // bounded by PageSize
