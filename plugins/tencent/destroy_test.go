package main

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

type fakeDisk struct {
	state, instance string
	deleteWith      bool
}

type fakeEIP struct{ status, instance, kind string }

func first(v any) string {
	list, _ := v.([]any)
	if len(list) == 0 {
		return ""
	}
	s, _ := list[0].(string)
	return s
}

// serveStorage follows the CBS DiskSet and VPC AddressSet shapes.
func (f *fakeAPI) serveStorage(w http.ResponseWriter, action string, p map[string]any) bool {
	var fname, fval string
	if fl, found := p["Filters"].([]any); found {
		m := fl[0].(map[string]any)
		fname, fval = m["Name"].(string), first(m["Values"])
	}
	switch action {
	case "DescribeDisks":
		ids, _ := p["DiskIds"].([]any)
		set := []map[string]any{}
		for id, d := range f.disks {
			if len(ids) > 0 && !slices.Contains(ids, any(id)) {
				continue
			}
			set = append(set, map[string]any{"DiskId": id, "DiskState": d.state, "InstanceId": d.instance, "Portable": true, "DeleteWithInstance": d.deleteWith})
		}
		ok(w, map[string]any{"DiskSet": set, "TotalCount": len(set)})
	case "DescribeAddresses":
		set := []map[string]any{}
		for id, a := range f.eips {
			if fname != "instance-id" || a.instance != fval {
				continue
			}
			set = append(set, map[string]any{"AddressId": id, "AddressStatus": a.status, "AddressType": a.kind, "InstanceId": a.instance})
		}
		ok(w, map[string]any{"AddressSet": set})
	default:
		return false
	}
	return true
}

func (f *fakeAPI) detach(instance string) {
	for _, d := range f.disks {
		if d.instance == instance {
			d.instance, d.state = "", "UNATTACHED"
		}
	}
	for _, a := range f.eips {
		if a.instance == instance {
			a.instance, a.status = "", "UNBIND"
		}
	}
}

func seedAttached(t *testing.T, f *fakeAPI, c pluginpb.CloudProviderServiceClient) *pluginpb.DeleteCloudServerRequest {
	t.Helper()
	r, err := c.CreateServer(context.Background(), &pluginpb.CreateCloudServerRequest{Credential: good(), Region: "ap-singapore", Size: "S5.LARGE8", ProvisionId: "p-own"})
	if err != nil {
		t.Fatal(err)
	}
	_, id, _ := strings.Cut(r.GetServerId(), "/")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disks = map[string]*fakeDisk{
		"disk-data0001": {state: "ATTACHED", instance: id},
	}
	f.insts[id].disks = []string{"disk-data0001"}
	f.eips = map[string]*fakeEIP{
		"eip-user0001": {status: "BIND", instance: id, kind: "EIP"},
		"eip-wan00001": {status: "BIND", instance: id, kind: publicIPClass},
	}
	return &pluginpb.DeleteCloudServerRequest{Credential: good(), ServerId: r.GetServerId()}
}

func assertKept(t *testing.T, f *fakeAPI) {
	t.Helper()
	for _, c := range f.calls {
		switch c.action {
		case "TerminateDisks", "ReleaseAddresses", "ModifyDiskAttributes", "ModifyAddressAttribute":
			t.Fatalf("%s must never run", c.action)
		case "TerminateInstances":
			if c.p["ReleaseAddress"] != false || c.p["ReleasePrepaidDataDisks"] != false {
				t.Fatalf("terminate releases user resources: %v", c.p)
			}
		}
	}
}

func TestDestroyKeepsAndReportsUserDiskAndEip(t *testing.T) {
	f, c := setup(t)
	req := seedAttached(t, f, c)
	_, err := c.DeleteServer(context.Background(), req)
	if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "disk ap-singapore/disk-data0001") ||
		!strings.Contains(err.Error(), "eip ap-singapore/eip-user0001") || strings.Contains(err.Error(), "eip-wan00001") {
		t.Fatalf("err = %v", err)
	}
	if len(f.insts) != 0 {
		t.Fatal("the instance must be terminated")
	}
	if _, err := c.DeleteServer(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	assertKept(t, f)
}

func TestUserDiskAndEipSurviveAFailedTerminateThenDetach(t *testing.T) {
	f, c := setup(t)
	req := seedAttached(t, f, c)
	f.denyPx = "TerminateInstances"
	if _, err := c.DeleteServer(context.Background(), req); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("err = %v", err)
	}
	f.denyPx = ""
	for id, in := range f.insts {
		f.detach(id)
		in.disks = nil
	}
	if _, err := c.DeleteServer(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	assertKept(t, f)
}

func TestDestroyRefusesWhenAUserDiskCouldBeDeleted(t *testing.T) {
	for name, prep := range map[string]func(*fakeAPI){
		"flagged":   func(f *fakeAPI) { f.disks["disk-data0001"].deleteWith = true },
		"unknown":   func(f *fakeAPI) { delete(f.disks, "disk-data0001") },
		"no access": func(f *fakeAPI) { f.denyPx = "DescribeDisks" },
	} {
		f, c := setup(t)
		req := seedAttached(t, f, c)
		prep(f)
		if _, err := c.DeleteServer(context.Background(), req); err == nil || len(f.actions("TerminateInstances")) != 0 {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
}
