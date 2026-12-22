package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
)

type fakeVpc struct {
	id, region, name, cidr, token string
	tags                          map[string]string
	reads                         int
}

type fakeVsw struct {
	id, region, vpc, zone, name, cidr, token string
	reads                                    int
}

// fakeNet is the VPC, vSwitch and zone disk state of the fake, kept apart from the ECS instances.
type fakeNet struct {
	vpcs         []*fakeVpc
	vsws         []*fakeVsw
	disks        map[string]map[string][]string // type -> zone -> supported system disk categories, nil means every type in zones a and b
	imageSize    map[string]int
	currency     string
	pendingReads int
	hideOnce     map[string]bool
	groupVpc     map[string]string
	seq          int
	sgToken      map[string]string
}

func isVpcAction(a string) bool {
	switch a {
	case "DescribeVpcs", "CreateVpc", "DescribeVSwitches", "CreateVSwitch", "DescribeEipAddresses", "ReleaseEipAddress":
		return true
	}
	return false
}

func (n *fakeNet) cur() string {
	if n.currency == "" {
		return "USD"
	}
	return n.currency
}

func (n *fakeNet) noteGroup(gid string, q url.Values) {
	if n.groupVpc == nil {
		n.groupVpc = map[string]string{}
	}
	n.groupVpc[gid] = q.Get("VpcId")
	if n.sgToken == nil {
		n.sgToken = map[string]string{}
	}
	n.sgToken[q.Get("ClientToken")] = gid
}

func (n *fakeNet) zonesFor(typ, region string) map[string][]string {
	if n.disks == nil {
		return map[string][]string{region + "a": {"cloud_essd", "cloud_efficiency"}, region + "b": {"cloud_essd", "cloud_efficiency"}}
	}
	return n.disks[typ]
}

// priceOK refuses a system disk category the type does not offer, as the real DescribePrice does.
func (n *fakeNet) priceOK(w http.ResponseWriter, f *fakeAPI, q url.Values, region string) bool {
	for _, cats := range n.zonesFor(q.Get("InstanceType"), region) {
		for _, c := range cats {
			if c == q.Get("SystemDisk.Category") {
				return true
			}
		}
	}
	f.errOut(w, 400, "InvalidInstanceType.NotSupportDiskCategory", "disk category not supported")
	return false
}

// vswitchOK is what RunInstances needs: a real vSwitch and a group inside the same VPC.
func (n *fakeNet) vswitchOK(q url.Values) bool {
	for _, v := range n.vsws {
		if v.id == q.Get("VSwitchId") && n.groupVpc[q.Get("SecurityGroupId")] == v.vpc {
			return true
		}
	}
	return false
}

func (n *fakeNet) serve(w http.ResponseWriter, f *fakeAPI, action string, q url.Values, region string) bool {
	out := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	status := func(reads *int) string {
		*reads++
		if *reads <= n.pendingReads {
			return "Pending"
		}
		return "Available"
	}
	switch action {
	case "DescribeAvailableResource":
		zs := n.zonesFor(q.Get("InstanceType"), region)
		ids := []string{}
		for z := range zs {
			ids = append(ids, z)
		}
		sort.Strings(ids)
		list := []map[string]any{}
		for _, z := range ids {
			sup := []map[string]string{}
			for _, c := range zs[z] {
				sup = append(sup, map[string]string{"Value": c, "Status": "Available"})
			}
			list = append(list, map[string]any{"ZoneId": z, "Status": "Available", "AvailableResources": map[string]any{"AvailableResource": []map[string]any{
				{"Type": "SystemDisk", "SupportedResources": map[string]any{"SupportedResource": sup}},
			}}})
		}
		out(map[string]any{"AvailableZones": map[string]any{"AvailableZone": list}})
	case "DescribeVpcs":
		list := []map[string]string{}
		hide := n.hideOnce[action]
		delete(n.hideOnce, action)
		for _, v := range n.vpcs {
			if hide || v.region != region || v.name != q.Get("VpcName") || v.tags[q.Get("Tag.1.Key")] != q.Get("Tag.1.Value") {
				continue
			}
			list = append(list, map[string]string{"VpcId": v.id, "VpcName": v.name, "CidrBlock": v.cidr, "Status": status(&v.reads)})
		}
		out(map[string]any{"Vpcs": map[string]any{"Vpc": list}})
	case "CreateVpc":
		for _, v := range n.vpcs {
			if v.region != region {
				continue
			}
			if v.token == q.Get("ClientToken") {
				out(map[string]string{"VpcId": v.id})
				return true
			}
			if v.name == q.Get("VpcName") {
				f.errOut(w, 400, "InvalidVpcName.Duplicate", "name exists")
				return true
			}
		}
		n.seq++
		v := &fakeVpc{id: fmt.Sprintf("vpc-%d", n.seq), region: region, name: q.Get("VpcName"), cidr: q.Get("CidrBlock"), token: q.Get("ClientToken"), tags: map[string]string{}}
		for i := 1; q.Get(fmt.Sprintf("Tag.%d.Key", i)) != ""; i++ {
			v.tags[q.Get(fmt.Sprintf("Tag.%d.Key", i))] = q.Get(fmt.Sprintf("Tag.%d.Value", i))
		}
		n.vpcs = append(n.vpcs, v)
		out(map[string]string{"VpcId": v.id})
	case "DescribeVSwitches":
		list := []map[string]string{}
		hide := n.hideOnce[action]
		delete(n.hideOnce, action)
		for _, v := range n.vsws {
			if hide || v.region != region || v.vpc != q.Get("VpcId") || v.zone != q.Get("ZoneId") || v.name != q.Get("VSwitchName") {
				continue
			}
			list = append(list, map[string]string{"VSwitchId": v.id, "VSwitchName": v.name, "CidrBlock": v.cidr, "Status": status(&v.reads)})
		}
		out(map[string]any{"VSwitches": map[string]any{"VSwitch": list}})
	case "CreateVSwitch":
		for _, v := range n.vsws {
			if v.token == q.Get("ClientToken") {
				out(map[string]string{"VSwitchId": v.id})
				return true
			}
			if v.vpc == q.Get("VpcId") && v.cidr == q.Get("CidrBlock") {
				f.errOut(w, 400, "InvalidCidrBlock.Overlapped", "cidr overlaps")
				return true
			}
		}
		n.seq++
		v := &fakeVsw{id: fmt.Sprintf("vsw-%d", n.seq), region: region, vpc: q.Get("VpcId"), zone: q.Get("ZoneId"), name: q.Get("VSwitchName"), cidr: q.Get("CidrBlock"), token: q.Get("ClientToken")}
		n.vsws = append(n.vsws, v)
		out(map[string]string{"VSwitchId": v.id})
	default:
		return false
	}
	return true
}
