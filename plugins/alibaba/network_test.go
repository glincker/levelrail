package main

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

const testRegion = "ap-southeast-1"

func newCreate(prov string) *pluginpb.CreateCloudServerRequest {
	return &pluginpb.CreateCloudServerRequest{Credential: good(), Region: testRegion, Size: "ecs.g6.large", ProvisionId: prov}
}

func TestFirstCreateBuildsTheNetworkOnceAndLaterCreatesReuseIt(t *testing.T) {
	f, c := setup(t)
	for _, prov := range []string{"prov-a", "prov-b"} {
		if _, err := c.CreateServer(context.Background(), newCreate(prov)); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(f.actions("CreateVpc")); n != 1 || len(f.actions("CreateVSwitch")) != 1 || len(f.actions("CreateSecurityGroup")) != 1 {
		t.Fatalf("network must be made once: vpc %d vsw %d sg %d", n, len(f.actions("CreateVSwitch")), len(f.actions("CreateSecurityGroup")))
	}
	vpc, vsw, sg := f.actions("CreateVpc")[0].q, f.actions("CreateVSwitch")[0].q, f.actions("CreateSecurityGroup")[0].q
	if vpc.Get("CidrBlock") != vpcCIDR || vpc.Get("VpcName") != networkVpcName || vpc.Get("Tag.1.Key") != managedTagKey || vpc.Get("ClientToken") == "" {
		t.Fatalf("vpc %v", vpc)
	}
	if vsw.Get("CidrBlock") != "10.84.0.0/24" || vsw.Get("ZoneId") != testRegion+"a" || vsw.Get("Tag.1.Key") != managedTagKey || vsw.Get("VpcId") != "vpc-1" {
		t.Fatalf("vswitch %v", vsw)
	}
	if sg.Get("VpcId") != "vpc-1" || sg.Get("Tag.1.Key") != managedTagKey {
		t.Fatalf("group %v", sg)
	}
	for _, r := range f.actions("RunInstances") {
		if r.q.Get("VSwitchId") != "vsw-2" || r.q.Get("SecurityGroupId") != "sg-1" {
			t.Fatalf("run lacks the network: %v", r.q)
		}
	}
}

func TestConcurrentCreatesConvergeOnOneNetwork(t *testing.T) {
	f, c := setup(t)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := c.CreateServer(context.Background(), newCreate(fmt.Sprintf("prov-%d", i)))
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.net.vpcs) != 1 || len(f.net.vsws) != 1 || len(f.groups) != 1 {
		t.Fatalf("expected one network, got vpc %d vsw %d sg %d", len(f.net.vpcs), len(f.net.vsws), len(f.groups))
	}
}

func TestNetworkWaitsForAvailableButIsBounded(t *testing.T) {
	f, c := setup(t)
	f.net.pendingReads = 2
	if _, err := c.CreateServer(context.Background(), newCreate("prov-w")); err != nil {
		t.Fatal(err)
	}
	f2, c2 := setup(t)
	f2.net.pendingReads = 100000
	_, err := c2.CreateServer(context.Background(), newCreate("prov-never"))
	if status.Code(err) != codes.DeadlineExceeded || len(f2.actions("RunInstances")) != 0 {
		t.Fatalf("a network that never turns Available must stop the create: %v", err)
	}
}

func TestDuplicateNetworkConflictIsReadAgainAndReused(t *testing.T) {
	f, c := setup(t)
	f.net.vpcs = append(f.net.vpcs, &fakeVpc{id: "vpc-seed", region: testRegion, name: networkVpcName, cidr: vpcCIDR, token: "other", tags: map[string]string{managedTagKey: managedTagValue}})
	f.net.vsws = append(f.net.vsws, &fakeVsw{id: "vsw-seed", region: testRegion, vpc: "vpc-seed", zone: testRegion + "a", name: vswitchPrefix + testRegion + "a", cidr: "10.84.0.0/24", token: "other"})
	f.net.hideOnce = map[string]bool{"DescribeVpcs": true, "DescribeVSwitches": true}
	if _, err := c.CreateServer(context.Background(), newCreate("prov-d")); err != nil {
		t.Fatal(err)
	}
	run := f.actions("RunInstances")
	if len(f.net.vpcs) != 1 || len(f.net.vsws) != 1 || len(run) != 1 || run[0].q.Get("VSwitchId") != "vsw-seed" {
		t.Fatalf("seeded network must be reused: vpcs %d vsws %d run %v", len(f.net.vpcs), len(f.net.vsws), run)
	}
}

func TestDeleteNeverRemovesSharedNetwork(t *testing.T) {
	f, c := setup(t)
	made, err := c.CreateServer(context.Background(), newCreate("prov-x"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.DeleteServer(context.Background(), &pluginpb.DeleteCloudServerRequest{Credential: good(), ServerId: made.GetServerId()}); err != nil {
		t.Fatal(err)
	}
	for _, call := range f.calls {
		if strings.HasPrefix(call.action, "Delete") && call.action != "DeleteInstance" {
			t.Fatalf("delete touched shared network: %s", call.action)
		}
	}
}

func TestDiskCategoryFollowsTypeAndZone(t *testing.T) {
	cases := []struct {
		name  string
		zones map[string][]string
		zone  string
		cat   string
	}{
		{"essd wins", map[string][]string{testRegion + "a": {"cloud_efficiency", "cloud_essd", "cloud_auto"}}, "a", "cloud_essd"},
		{"auto before efficiency", map[string][]string{testRegion + "a": {"cloud_efficiency", "cloud_auto"}}, "a", "cloud_auto"},
		{"falls back to efficiency", map[string][]string{testRegion + "a": {"cloud_ssd", "cloud_efficiency"}}, "a", "cloud_efficiency"},
		{"last resort ssd", map[string][]string{testRegion + "a": {"cloud_ssd"}}, "a", "cloud_ssd"},
		{"zone without a usable category is passed over", map[string][]string{testRegion + "a": {"cloud"}, testRegion + "b": {"cloud_auto"}}, "b", "cloud_auto"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, c := setup(t)
			f.net.disks = map[string]map[string][]string{"ecs.g6.large": tc.zones}
			if _, err := c.CreateServer(context.Background(), newCreate("prov-disk")); err != nil {
				t.Fatal(err)
			}
			run := f.actions("RunInstances")[0].q
			if run.Get("SystemDisk.Category") != tc.cat || f.actions("CreateVSwitch")[0].q.Get("ZoneId") != testRegion+tc.zone {
				t.Fatalf("category %q zone %q", run.Get("SystemDisk.Category"), f.actions("CreateVSwitch")[0].q.Get("ZoneId"))
			}
		})
	}
}

func TestSizesWithoutADiskCategoryAreSkippedAndNotCreated(t *testing.T) {
	f, c := setup(t)
	f.net.disks = map[string]map[string][]string{"ecs.s6-c1m1.small": {testRegion + "a": {"cloud_efficiency"}}, "ecs.g6.large": {testRegion + "a": {"cloud"}}}
	sizes, err := listSizes(c)
	if err != nil || len(sizes) != 1 || sizes[0].GetId() != "ecs.s6-c1m1.small" {
		t.Fatalf("sizes %v %v", sizes, err)
	}
	for _, p := range f.actions("DescribePrice") {
		if p.q.Get("InstanceType") == "ecs.g6.large" {
			t.Fatal("a size without a disk category must not be priced")
		}
	}
	_, err = c.CreateServer(context.Background(), newCreate("prov-none"))
	if status.Code(err) != codes.FailedPrecondition || len(f.actions("RunInstances")) != 0 || len(f.actions("CreateVpc")) != 0 {
		t.Fatalf("fail closed: %v", err)
	}
}

func TestPriceAndCreateUseTheSameCategoryAndImageMinimumSize(t *testing.T) {
	f, c := setup(t)
	f.net.disks = map[string]map[string][]string{"ecs.g6.large": {testRegion + "a": {"cloud_auto"}}, "ecs.s6-c1m1.small": {testRegion + "a": {"cloud_auto"}}}
	f.net.imageSize = map[string]int{"ubuntu_24_04_x64_20G_alibase_20250101.vhd": 60}
	sizes, err := listSizes(c)
	if err != nil || len(sizes) != 2 || sizes[0].GetDiskGb() != 60 {
		t.Fatalf("sizes %v %v", sizes, err)
	}
	if _, err := c.CreateServer(context.Background(), newCreate("prov-p")); err != nil {
		t.Fatal(err)
	}
	run := f.actions("RunInstances")[0].q
	for _, p := range f.actions("DescribePrice") {
		if p.q.Get("SystemDisk.Category") != "cloud_auto" || p.q.Get("SystemDisk.Size") != "60" {
			t.Fatalf("price used %v", p.q)
		}
	}
	if run.Get("SystemDisk.Category") != "cloud_auto" || run.Get("SystemDisk.Size") != "60" {
		t.Fatalf("run used %v", run)
	}
	f.net.imageSize = map[string]int{"ubuntu_24_04_x64_20G_alibase_20250101.vhd": 20}
	if _, err := c.CreateServer(context.Background(), newCreate("prov-q")); err != nil {
		t.Fatal(err)
	}
	if got := f.actions("RunInstances")[1].q.Get("SystemDisk.Size"); got != "40" {
		t.Fatalf("a small image keeps the 40 GiB default, got %s", got)
	}
}

func TestPriceCurrencyIsPassedThrough(t *testing.T) {
	f, c := setup(t)
	f.net.currency = "CNY"
	sizes, err := listSizes(c)
	if err != nil || len(sizes) == 0 {
		t.Fatalf("%v %v", sizes, err)
	}
	for _, s := range sizes {
		if s.GetCurrency() != "CNY" {
			t.Fatalf("currency %q", s.GetCurrency())
		}
	}
}

func TestEnsureNetworkReportsOnlyWhatItMade(t *testing.T) {
	f := newFake()
	hs := httptest.NewServer(f)
	t.Cleanup(hs.Close)
	cl := newClient(hs.URL)
	cl.sleep = func(context.Context, time.Duration) error { return nil }
	s := &service{cl: cl}
	cr := mustCreds(t, good())
	first, err := s.ensureNetwork(context.Background(), cr, testRegion, testRegion+"a", false, nil)
	if err != nil || !first.CreatedVpc || !first.CreatedVSwitch || !first.CreatedGroup {
		t.Fatalf("first %+v %v", first, err)
	}
	again, err := s.ensureNetwork(context.Background(), cr, testRegion, testRegion+"a", false, nil)
	if err != nil || again.CreatedVpc || again.CreatedVSwitch || again.CreatedGroup || again.VSwitchID != first.VSwitchID {
		t.Fatalf("second %+v %v", again, err)
	}
}
