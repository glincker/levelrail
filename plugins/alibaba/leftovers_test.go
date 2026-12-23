package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

const leftRegion = "ap-southeast-1"

func atoiOr(s string) int { n, _ := strconv.Atoi(s); return n }

type fakeRes struct {
	id, region, status string
	tagged             bool
	instance           string
	deleteWith         bool
	kind, provision    string // disk type, provision tag value (default p)
}

// fakeLeft serves disks and EIPs, which the instance fake does not know.
type fakeLeft struct{ disks, eips []*fakeRes }

func tagsOf(r *fakeRes, key string) map[string]any {
	tags := []map[string]string{}
	if r.tagged {
		v := r.provision
		if v == "" {
			v = "p"
		}
		tags = append(tags, map[string]string{key: provisionKey, strings.TrimSuffix(key, "Key") + "Value": v})
	}
	return map[string]any{"Tag": tags}
}

func (l *fakeLeft) detach(instance string) {
	for _, r := range append(append([]*fakeRes{}, l.disks...), l.eips...) {
		if r.instance == instance && !r.deleteWith {
			r.instance, r.status = "", "Available"
		}
	}
}

func (l *fakeLeft) serve(w http.ResponseWriter, f *fakeAPI, action string, q url.Values, region string) bool {
	switch action {
	case "DescribeDisks":
		l.list(w, l.disks, q, region, "Disks", "Disk", "DiskId", "TagKey", "DiskIds")
	case "DescribeEipAddresses":
		l.list(w, l.eips, q, region, "EipAddresses", "EipAddress", "AllocationId", "Key", "")
	case "DeleteDisk":
		l.disks = l.drop(w, f, l.disks, q.Get("DiskId"))
	case "ReleaseEipAddress":
		l.eips = l.drop(w, f, l.eips, q.Get("AllocationId"))
	default:
		return false
	}
	return true
}

func (l *fakeLeft) list(w http.ResponseWriter, all []*fakeRes, q url.Values, region, outer, inner, idKey, tagKey, idsParam string) {
	var ids []string
	if idsParam != "" && q.Get(idsParam) != "" {
		_ = json.Unmarshal([]byte(q.Get(idsParam)), &ids)
	}
	if v := q.Get("AllocationId"); v != "" {
		ids = []string{v}
	}
	list := []map[string]any{}
	for _, r := range all {
		if r.region != region || (len(ids) > 0 && !contains(ids, r.id)) || (q.Get("Status") != "" && q.Get("Status") != r.status) {
			continue
		}
		list = append(list, map[string]any{idKey: r.id, "Status": r.status, "Tags": tagsOf(r, tagKey), "InstanceId": r.instance, "Type": r.kind, "DeleteWithInstance": r.deleteWith})
	}
	sort.Slice(list, func(i, j int) bool { return list[i][idKey].(string) < list[j][idKey].(string) })
	total := len(list)
	if pn, ps := atoiOr(q.Get("PageNumber")), atoiOr(q.Get("PageSize")); pn > 0 && ps > 0 {
		lo := min((pn-1)*ps, total)
		list = list[lo:min(lo+ps, total)]
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"TotalCount": total, outer: map[string]any{inner: list}})
}

func (l *fakeLeft) drop(w http.ResponseWriter, f *fakeAPI, all []*fakeRes, id string) []*fakeRes {
	for i, r := range all {
		if r.id == id {
			_ = json.NewEncoder(w).Encode(map[string]string{"RequestId": "R"})
			return append(all[:i:i], all[i+1:]...)
		}
	}
	f.errOut(w, 404, "InvalidDiskId.NotFound", "gone")
	return all
}

func listLeft(t *testing.T, c pluginpb.CloudProviderServiceClient) map[string]*pluginpb.CloudServerRef {
	t.Helper()
	r, err := c.ListServersByTag(context.Background(), &pluginpb.ListCloudServersByTagRequest{Credential: good(), Tag: leftoverTag})
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]*pluginpb.CloudServerRef{}
	for _, s := range r.GetServers() {
		m[s.GetServerId()] = s
	}
	return m
}

func del(c pluginpb.CloudProviderServiceClient, id string) error {
	_, err := c.DeleteServer(context.Background(), &pluginpb.DeleteCloudServerRequest{Credential: good(), ServerId: id})
	return err
}

func seedLeft(f *fakeAPI) {
	f.insts["i-left0001"] = &fakeInst{id: "i-left0001", region: leftRegion, name: "n1", status: "Running", tags: map[string]string{provisionKey: "p1"}}
	f.insts["i-user0001"] = &fakeInst{id: "i-user0001", region: leftRegion, name: "mine", status: "Running", tags: map[string]string{}}
	f.left.disks = []*fakeRes{
		{id: "d-free0001", region: leftRegion, status: "Available", tagged: true},
		{id: "d-used0001", region: leftRegion, status: "In_use", tagged: true},
		{id: "d-user0001", region: leftRegion, status: "Available", tagged: false},
		{id: "d-mark0001", region: leftRegion, status: "Available", tagged: true, provision: markPrefix + "i-gone0001"},
	}
	f.left.eips = []*fakeRes{
		{id: "eip-free0001", region: leftRegion, status: "Available", tagged: true},
		{id: "eip-user0001", region: leftRegion, status: "Available", tagged: false},
	}
}

func TestLeftoversListTaggedInstanceUnattachedDiskAndEip(t *testing.T) {
	f, c := setup(t)
	seedLeft(f)
	f.net.vpcs = []*fakeVpc{{id: "vpc-9", region: leftRegion, name: networkVpcName, tags: map[string]string{managedTagKey: managedTagValue}}}
	f.groups[leftRegion+"/"+groupName] = "sg-1"
	f.net.groupVpc = map[string]string{"sg-1": "vpc-9"}
	got := listLeft(t, c)
	for _, want := range []string{leftRegion + "/i-left0001", "disk:" + leftRegion + "/d-free0001", "eip:" + leftRegion + "/eip-free0001", "vpc:" + leftRegion + "/vpc-9", "sg:" + leftRegion + "/sg-1"} {
		if got[want] == nil {
			t.Fatalf("missing %s in %v", want, got)
		}
	}
	for _, not := range []string{leftRegion + "/i-user0001", "disk:" + leftRegion + "/d-used0001", "disk:" + leftRegion + "/d-user0001", "disk:" + leftRegion + "/d-mark0001", "eip:" + leftRegion + "/eip-user0001"} {
		if got[not] != nil {
			t.Fatalf("%s must not be listed", not)
		}
	}
	if n := len(f.actions("DescribeDisks")); n != len(regions) {
		t.Fatalf("disk scans %d, offered regions %d", n, len(regions))
	}
	if got["vpc:"+leftRegion+"/vpc-9"].GetName() == "" {
		t.Fatal("a kept resource must carry its reason")
	}
}

func TestLeftoversPageOverTwoPages(t *testing.T) {
	f, c := setup(t)
	t.Setenv(pageSizeEnv, "2")
	for i := range 3 {
		f.left.disks = append(f.left.disks, &fakeRes{id: fmt.Sprintf("d-page%04d", i), region: leftRegion, status: "Available", tagged: true})
	}
	got := listLeft(t, c)
	for i := range 3 {
		if got["disk:"+leftRegion+"/"+fmt.Sprintf("d-page%04d", i)] == nil {
			t.Fatalf("page item %d missing: %v", i, got)
		}
	}
	if n := len(f.actions("DescribeDisks")); n < len(regions)+1 {
		t.Fatalf("expected a second page call, saw %d describes", n)
	}
}

func TestLeftoverDeleteRefusesUntaggedAndAttached(t *testing.T) {
	f, c := setup(t)
	seedLeft(f)
	for _, id := range []string{leftRegion + "/i-user0001", "disk:" + leftRegion + "/d-user0001", "disk:" + leftRegion + "/d-mark0001", "disk:" + leftRegion + "/d-used0001", "eip:" + leftRegion + "/eip-user0001"} {
		if err := del(c, id); status.Code(err) != codes.FailedPrecondition {
			t.Fatalf("%s: want refusal, got %v", id, err)
		}
	}
	for _, a := range []string{"DeleteInstance", "DeleteDisk", "ReleaseEipAddress"} {
		if n := len(f.actions(a)); n != 0 {
			t.Fatalf("%s ran %d times on a resource that must be kept", a, n)
		}
	}
}

func TestLeftoverDeleteIsIdempotentAndChecksTagFirst(t *testing.T) {
	f, c := setup(t)
	seedLeft(f)
	for i := range 2 {
		for _, id := range []string{leftRegion + "/i-left0001", "disk:" + leftRegion + "/d-free0001", "eip:" + leftRegion + "/eip-free0001"} {
			if err := del(c, id); err != nil {
				t.Fatalf("round %d %s: %v", i, id, err)
			}
		}
	}
	if len(f.insts) != 1 || len(f.left.disks) != 3 || len(f.left.eips) != 1 {
		t.Fatalf("state after cleanup: %d %d %d", len(f.insts), len(f.left.disks), len(f.left.eips))
	}
	if n := len(f.actions("DeleteDisk")); n != 1 {
		t.Fatalf("second delete must not call the API again, saw %d", n)
	}
}

func TestSharedNetworkIsNeverDeleted(t *testing.T) {
	f, c := setup(t)
	seedLeft(f)
	for _, id := range []string{"vpc:" + leftRegion + "/vpc-9", "vsw:" + leftRegion + "/vsw-1", "sg:" + leftRegion + "/sg-1"} {
		if err := del(c, id); status.Code(err) != codes.FailedPrecondition {
			t.Fatalf("%s: want kept, got %v", id, err)
		}
	}
	for _, id := range []string{leftRegion + "/i-left0001", "disk:" + leftRegion + "/d-free0001", "eip:" + leftRegion + "/eip-free0001"} {
		_ = del(c, id)
	}
	for _, rec := range f.calls {
		switch rec.action {
		case "DeleteVpc", "DeleteVSwitch", "DeleteSecurityGroup":
			t.Fatalf("network must never be deleted, saw %s", rec.action)
		}
	}
}
