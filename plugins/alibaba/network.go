package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"sort"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	vpcVersion      = "2016-04-28"
	networkVpcName  = "levelrail-vpc"
	vswitchPrefix   = "levelrail-vsw-"
	managedTagKey   = "levelrail-managed"
	managedTagValue = "network"
	// vpcCIDR is a /16 and each zone gets its own /24 from it, so zones never overlap.
	vpcCIDR          = "10.84.0.0/16"
	networkPollEvery = 2 * time.Second
	networkPollCap   = 90 * time.Second
	statusAvailable  = "Available"
)

// diskPreference is the order a system disk category is tried in.
var diskPreference = []string{"cloud_essd", "cloud_auto", "cloud_efficiency", "cloud_ssd"}

// flex reads a list that the API sends either as an array or wrapped in one object key.
type flex[T any] struct{ Items []T }

func (f *flex[T]) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, &f.Items); err == nil {
		return nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	for _, v := range m {
		if err := json.Unmarshal(v, &f.Items); err == nil {
			return nil
		}
	}
	return nil
}

// network is what a create needs, plus which parts this call made so a test can remove only those.
type network struct {
	VpcID, VSwitchID, GroupID                string
	CreatedVpc, CreatedVSwitch, CreatedGroup bool
	vpcCidr                                  string
}

func (cl *client) vpcBase(region string) string {
	if cl.base != "" {
		return cl.base
	}
	return "https://vpc." + region + ".aliyuncs.com"
}

func (cl *client) vpcCall(ctx context.Context, c creds, region, action string, q url.Values, retry bool) (reply, error) {
	sc, tok, err := cl.signer(ctx, c)
	if err != nil {
		return reply{}, err
	}
	return cl.send(ctx, sc, tok, cl.vpcBase(region), vpcVersion, region, action, q, retry)
}

func (cl *client) vpcGet(ctx context.Context, c creds, region, action string, q url.Values, into any) error {
	r, err := cl.vpcCall(ctx, c, region, action, q, true)
	if err != nil {
		return err
	}
	if !okCode(r.code) {
		return fail(c, r)
	}
	return decode(r, into)
}

type vpcJSON struct {
	ID     string `json:"VpcId"`
	Name   string `json:"VpcName"`
	CIDR   string `json:"CidrBlock"`
	Status string `json:"Status"`
}

type vswJSON struct {
	ID     string `json:"VSwitchId"`
	Name   string `json:"VSwitchName"`
	CIDR   string `json:"CidrBlock"`
	Status string `json:"Status"`
}

// findVpc looks our VPC up by name and the managed tag, so a VPC the user made by hand is never taken over.
func (s *service) findVpc(ctx context.Context, c creds, region string) (vpcJSON, error) {
	q := url.Values{"VpcName": {networkVpcName}, "Tag.1.Key": {managedTagKey}, "Tag.1.Value": {managedTagValue}, "PageSize": {"50"}}
	var body struct {
		Vpcs flex[vpcJSON] `json:"Vpcs"`
	}
	if err := s.cl.vpcGet(ctx, c, region, "DescribeVpcs", q, &body); err != nil {
		return vpcJSON{}, err
	}
	var pick vpcJSON
	for _, v := range body.Vpcs.Items {
		if v.Name != networkVpcName || v.ID == "" {
			continue
		}
		if pick.ID == "" || (v.Status == statusAvailable && pick.Status != statusAvailable) {
			pick = v
		}
	}
	return pick, nil
}

func (s *service) findVSwitch(ctx context.Context, c creds, region, vpcID, zone string) (vswJSON, error) {
	q := url.Values{"VpcId": {vpcID}, "ZoneId": {zone}, "VSwitchName": {vswitchPrefix + zone}, "PageSize": {"50"}}
	var body struct {
		VSwitches flex[vswJSON] `json:"VSwitches"`
	}
	if err := s.cl.vpcGet(ctx, c, region, "DescribeVSwitches", q, &body); err != nil {
		return vswJSON{}, err
	}
	for _, v := range body.VSwitches.Items {
		if v.Name == vswitchPrefix+zone && v.ID != "" {
			return v, nil
		}
	}
	return vswJSON{}, nil
}

// waitAvailable polls a bounded number of times and stops at the context deadline.
func (s *service) waitAvailable(ctx context.Context, what string, state func(context.Context) (string, error)) error {
	ctx, cancel := context.WithTimeout(ctx, networkPollCap)
	defer cancel()
	for range int(networkPollCap / networkPollEvery) {
		st, err := state(ctx)
		if err != nil {
			return err
		}
		if st == statusAvailable {
			return nil
		}
		if err := s.cl.sleep(ctx, networkPollEvery); err != nil {
			break
		}
	}
	return status.Error(codes.DeadlineExceeded, what+" did not become available in time")
}

// ensureVpc finds or creates the shared VPC. The ClientToken is fixed per region, so concurrent callers get the same VPC.
func (s *service) ensureVpc(ctx context.Context, c creds, region string, tags []string, n *network) error {
	v, err := s.findVpc(ctx, c, region)
	if err != nil {
		return err
	}
	if v.ID == "" {
		q := url.Values{"VpcName": {networkVpcName}, "CidrBlock": {vpcCIDR}, "Description": {"Managed by Levelrail"}, "ClientToken": {clientToken(region, "vpc/"+networkVpcName)}}
		applyTags(q, managedTagKey, managedTagValue, tags)
		r, err := s.cl.vpcCall(ctx, c, region, "CreateVpc", q, false)
		if err != nil {
			return err
		}
		if okCode(r.code) {
			var made struct {
				ID string `json:"VpcId"`
			}
			if err := decode(r, &made); err != nil {
				return err
			}
			if made.ID == "" {
				return status.Error(codes.Internal, "unexpected response from Alibaba Cloud")
			}
			v = vpcJSON{ID: made.ID, CIDR: vpcCIDR}
			n.CreatedVpc = true
		} else {
			// A name or CIDR conflict means another caller made it first: read it again and reuse it.
			again, ferr := s.findVpc(ctx, c, region)
			if ferr != nil || again.ID == "" {
				return fail(c, r)
			}
			v = again
		}
	}
	if v.CIDR == "" {
		v.CIDR = vpcCIDR
	}
	n.VpcID, n.vpcCidr = v.ID, v.CIDR
	return s.waitAvailable(ctx, "the VPC", func(ctx context.Context) (string, error) {
		cur, err := s.findVpc(ctx, c, region)
		if err != nil {
			return "", err
		}
		if cur.ID != v.ID {
			return "", nil
		}
		return cur.Status, nil
	})
}

// zoneSubnet gives the zone its own /24 inside the VPC /16, from the zone letter.
func zoneSubnet(vpc, zone string) (string, error) {
	p, err := netip.ParsePrefix(vpc)
	if err != nil || !p.Addr().Is4() || p.Bits() != 16 || zone == "" {
		return "", status.Error(codes.FailedPrecondition, "the Levelrail VPC does not have the expected address range")
	}
	idx := int(zone[len(zone)-1]) - 'a'
	if idx < 0 || idx > 25 {
		return "", status.Error(codes.InvalidArgument, "the zone id has no zone letter")
	}
	a := p.Addr().As4()
	return fmt.Sprintf("%d.%d.%d.0/24", a[0], a[1], idx), nil
}

func (s *service) ensureVSwitch(ctx context.Context, c creds, region, zone string, tags []string, n *network, vpcCidr string) error {
	v, err := s.findVSwitch(ctx, c, region, n.VpcID, zone)
	if err != nil {
		return err
	}
	if v.ID == "" {
		cidr, err := zoneSubnet(vpcCidr, zone)
		if err != nil {
			return err
		}
		q := url.Values{
			"VpcId": {n.VpcID}, "ZoneId": {zone}, "CidrBlock": {cidr}, "VSwitchName": {vswitchPrefix + zone},
			"Description": {"Managed by Levelrail"}, "ClientToken": {clientToken(region, "vsw/"+n.VpcID+"/"+zone)},
		}
		applyTags(q, managedTagKey, managedTagValue, tags)
		r, err := s.cl.vpcCall(ctx, c, region, "CreateVSwitch", q, false)
		if err != nil {
			return err
		}
		if okCode(r.code) {
			var made struct {
				ID string `json:"VSwitchId"`
			}
			if err := decode(r, &made); err != nil {
				return err
			}
			if made.ID == "" {
				return status.Error(codes.Internal, "unexpected response from Alibaba Cloud")
			}
			v = vswJSON{ID: made.ID}
			n.CreatedVSwitch = true
		} else {
			again, ferr := s.findVSwitch(ctx, c, region, n.VpcID, zone)
			if ferr != nil || again.ID == "" {
				return fail(c, r)
			}
			v = again
		}
	}
	n.VSwitchID = v.ID
	return s.waitAvailable(ctx, "the vSwitch", func(ctx context.Context) (string, error) {
		cur, err := s.findVSwitch(ctx, c, region, n.VpcID, zone)
		if err != nil {
			return "", err
		}
		if cur.ID != v.ID {
			return "", nil
		}
		return cur.Status, nil
	})
}

// ensureNetwork finds or creates the VPC, the zone vSwitch and the security group, in that order.
// It always returns what it made so far, so a caller can clean up after a failure.
func (s *service) ensureNetwork(ctx context.Context, c creds, region, zone string, ssh bool, tags []string) (network, error) {
	n := network{}
	if err := s.ensureVpc(ctx, c, region, tags, &n); err != nil {
		return n, err
	}
	if err := s.ensureVSwitch(ctx, c, region, zone, tags, &n, n.vpcCidr); err != nil {
		return n, err
	}
	id, created, err := s.ensureGroup(ctx, c, region, groupName, ssh, n.VpcID, tags)
	if err != nil {
		return n, err
	}
	n.GroupID, n.CreatedGroup = id, created
	return n, nil
}

// systemDiskGiB is the system disk size for an image: the default, or the image minimum when that is larger.
func (s *service) systemDiskGiB(ctx context.Context, c creds, region, image string) (uint64, error) {
	var body struct {
		Images flex[imageJSON] `json:"Images"`
	}
	if err := s.cl.get(ctx, c, region, "DescribeImages", url.Values{"ImageId": {image}, "Status": {"Available"}, "PageSize": {"10"}}, &body); err != nil {
		return 0, err
	}
	for _, im := range body.Images.Items {
		if im.ImageID == image {
			return uint64(max(sysDiskGB, im.Size)), nil
		}
	}
	return 0, status.Error(codes.InvalidArgument, "the image is not available in this region")
}

type placement struct{ zone, category string }

type supported struct {
	Value  string `json:"Value"`
	Status string `json:"Status"`
}

type zoneRes struct {
	ZoneID    string `json:"ZoneId"`
	Status    string `json:"Status"`
	Resources flex[struct {
		Supported flex[supported] `json:"SupportedResources"`
	}] `json:"AvailableResources"`
}

// place picks the first zone that offers the type with a system disk category it supports, using the
// preference order. The same answer feeds the price and the create, so they always agree. ok is false when none fits.
func (s *service) place(ctx context.Context, c creds, region, typ string) (placement, bool, error) {
	q := url.Values{
		"DestinationResource": {"SystemDisk"}, "InstanceType": {typ}, "InstanceChargeType": {"PostPaid"},
		"NetworkCategory": {"vpc"}, "IoOptimized": {"optimized"}, "ResourceType": {"instance"},
	}
	var body struct {
		Zones flex[zoneRes] `json:"AvailableZones"`
	}
	if err := s.cl.get(ctx, c, region, "DescribeAvailableResource", q, &body); err != nil {
		return placement{}, false, err
	}
	zones := body.Zones.Items
	sort.Slice(zones, func(i, j int) bool { return zones[i].ZoneID < zones[j].ZoneID })
	for _, z := range zones {
		if z.ZoneID == "" || (z.Status != "" && z.Status != statusAvailable) {
			continue
		}
		have := map[string]bool{}
		for _, r := range z.Resources.Items {
			for _, sp := range r.Supported.Items {
				if sp.Status == statusAvailable {
					have[sp.Value] = true
				}
			}
		}
		for _, cat := range diskPreference {
			if have[cat] {
				return placement{zone: z.ZoneID, category: cat}, true, nil
			}
		}
	}
	return placement{}, false, nil
}
