package main

import (
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func seedAttached(f *fakeAPI) string {
	const id = "i-own00001"
	f.insts[id] = &fakeInst{id: id, region: leftRegion, status: "Running", tags: map[string]string{provisionKey: "p"}, eip: "eip-user0001"}
	f.left.disks = []*fakeRes{
		{id: "d-sys00001", region: leftRegion, status: "In_use", instance: id, deleteWith: true, kind: systemDisk},
		{id: "d-data0001", region: leftRegion, status: "In_use", instance: id, kind: "data"},
	}
	f.left.eips = []*fakeRes{{id: "eip-user0001", region: leftRegion, status: "InUse", instance: id}}
	return leftRegion + "/" + id
}

func assertKept(t *testing.T, f *fakeAPI) {
	t.Helper()
	if len(f.left.disks) != 2 || len(f.left.eips) != 1 {
		t.Fatalf("disks %d eips %d", len(f.left.disks), len(f.left.eips))
	}
	for _, a := range []string{"DeleteDisk", "ReleaseEipAddress", "TagResources"} {
		if n := len(f.actions(a)); n != 0 {
			t.Fatalf("%s ran %d times", a, n)
		}
	}
}

func TestDestroyKeepsAndReportsUserDiskAndEip(t *testing.T) {
	f, c := setup(t)
	id := seedAttached(f)
	err := del(c, id)
	if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "disk:"+leftRegion+"/d-data0001") ||
		!strings.Contains(err.Error(), "eip:"+leftRegion+"/eip-user0001") || strings.Contains(err.Error(), "d-sys00001") {
		t.Fatalf("err = %v", err)
	}
	if len(f.insts) != 0 {
		t.Fatal("the instance must be deleted")
	}
	if err := del(c, id); err != nil {
		t.Fatal(err)
	}
	assertKept(t, f)
}

func TestUserDiskAndEipSurviveAFailedDeleteThenDetach(t *testing.T) {
	f, c := setup(t)
	id := seedAttached(f)
	f.denyPx = "DeleteInstance"
	if err := del(c, id); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("err = %v", err)
	}
	f.denyPx = ""
	f.left.detach("i-own00001")
	f.insts["i-own00001"].eip = ""
	if err := del(c, id); err != nil {
		t.Fatal(err)
	}
	assertKept(t, f)
}

func TestDestroyRefusesWhenTheProviderWouldDeleteAUserDisk(t *testing.T) {
	f, c := setup(t)
	id := seedAttached(f)
	f.left.disks[1].deleteWith = true
	err := del(c, id)
	if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "d-data0001") || len(f.actions("DeleteInstance")) != 0 {
		t.Fatalf("err = %v", err)
	}
}
