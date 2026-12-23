package main

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

const (
	bootVol   = "aaaaaaaa-0000-0000-0000-000000000001"
	dataVol   = "aaaaaaaa-0000-0000-0000-000000000002"
	spareVol  = "aaaaaaaa-0000-0000-0000-000000000003"
	otherSrv  = "bbbbbbbb-0000-0000-0000-000000000001"
	volPrefix = "/block/v1/zones/fr-par-1/volumes/"
)

// fakeVol follows the Block Storage v1 Volume shape.
type fakeVol struct {
	ID         string              `json:"id"`
	ProjectID  string              `json:"project_id"`
	Status     string              `json:"status"`
	Tags       []string            `json:"tags"`
	References []map[string]string `json:"references"`
	detaching  int                 // reads left before a terminate detach completes
}

func attachedVol(id string, servers ...string) *fakeVol {
	v := &fakeVol{ID: id, ProjectID: projectID, Status: "in_use", Tags: []string{"keep"}}
	for _, s := range servers {
		v.References = append(v.References, map[string]string{"product_resource_type": "instance_server", "product_resource_id": s, "status": "attached"})
	}
	return v
}

func (f *fakeAPI) detach(server string) {
	for _, v := range f.volumes {
		if len(v.References) == 1 && v.References[0]["product_resource_id"] == server {
			v.References[0]["status"] = "detaching"
			if v.detaching == 0 {
				v.detaching = 2
			}
		}
	}
}

func (f *fakeAPI) serveBlock(w http.ResponseWriter, r *http.Request, raw []byte) {
	out := func(code int, v any) {
		w.WriteHeader(code)
		if v != nil {
			_ = json.NewEncoder(w).Encode(v)
		}
	}
	if f.blockDenied {
		out(403, map[string]string{"type": "permissions_denied"})
		return
	}
	_, id, one := strings.Cut(r.URL.Path, "/volumes/")
	if !one {
		list := []*fakeVol{}
		for _, v := range f.volumes {
			if slices.Contains(v.Tags, r.URL.Query().Get("tags")) {
				list = append(list, v)
			}
		}
		out(200, map[string]any{"volumes": list, "total_count": len(list)})
		return
	}
	v := f.volumes[id]
	switch {
	case v == nil:
		out(404, map[string]string{"type": "not_found"})
	case r.Method == "PATCH":
		var b struct {
			Tags []string `json:"tags"`
		}
		_ = json.Unmarshal(raw, &b)
		v.Tags = b.Tags
		out(200, v)
	case r.Method == "DELETE" && len(v.References) > 0:
		out(412, map[string]string{"type": "precondition_failed", "message": "volume is in use"})
	case r.Method == "DELETE":
		delete(f.volumes, id)
		out(204, nil)
	default:
		out(200, v)
		if v.detaching > 0 && len(v.References) > 0 && v.References[0]["status"] == "detaching" {
			if v.detaching--; v.detaching == 0 {
				v.References, v.Status = nil, "available"
			}
		}
	}
}

// withVolumes creates a server with a block root volume, then attaches vols the way a user would.
func withVolumes(t *testing.T, f *fakeAPI, c pluginpb.CloudProviderServiceClient, vols ...string) (string, string) {
	t.Helper()
	f.sbsRoot = true
	r, err := c.CreateServer(context.Background(), &pluginpb.CreateCloudServerRequest{Credential: credJSON(goodKey), Region: "fr-par-1", Size: "DEV1-S", ProvisionId: "vol"})
	if err != nil {
		t.Fatal(err)
	}
	id := strings.TrimPrefix(r.GetServerId(), "fr-par-1/")
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, v := range vols {
		f.volumes[v] = attachedVol(v, id)
		f.servers["fr-par-1/"+id].Volumes[string(rune('1'+i))] = map[string]string{"id": v, "volume_type": sbsVolume}
	}
	return r.GetServerId(), id
}

func destroy(c pluginpb.CloudProviderServiceClient, serverID string) error {
	_, err := c.DeleteServer(context.Background(), &pluginpb.DeleteCloudServerRequest{Credential: credJSON(goodKey), ServerId: serverID})
	return err
}

func (f *fakeAPI) free(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.volumes[id].References, f.volumes[id].Status, f.volumes[id].detaching = nil, "available", 0
}

func TestDestroyDeletesOnlyTheVolumeCreateMade(t *testing.T) {
	f, c := setup(t)
	sid, id := withVolumes(t, f, c, dataVol)
	// A mark an older destroy wrote on the user's volume proves nothing.
	f.volumes[dataVol].Tags = append(f.volumes[dataVol].Tags, "levelrail-delete-"+id)
	err := destroy(c, sid)
	if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), dataVol) || strings.Contains(err.Error(), bootVol) {
		t.Fatalf("err %v", err)
	}
	f.free(dataVol)
	if err := destroy(c, sid); err != nil {
		t.Fatal(err)
	}
	if len(f.volumes) != 1 || f.count("DELETE "+volPrefix+dataVol) != 0 || f.count("PATCH "+volPrefix+dataVol) != 0 {
		t.Fatalf("volumes %v reqs %v", f.volumes, f.reqs)
	}
}

func TestUserVolumeSurvivesAFailedTerminateThenDetach(t *testing.T) {
	f, c := setup(t)
	sid, id := withVolumes(t, f, c, dataVol)
	f.fail429["POST /instance/v1/zones/fr-par-1/servers/"+id+"/action"] = 1
	if err := destroy(c, sid); err == nil || len(f.volumes) != 2 {
		t.Fatalf("err %v volumes %v", err, f.volumes)
	}
	f.free(dataVol)
	f.mu.Lock()
	delete(f.servers["fr-par-1/"+id].Volumes, "1")
	f.mu.Unlock()
	if err := destroy(c, sid); err != nil {
		t.Fatal(err)
	}
	if f.volumes[dataVol] == nil || f.volumes[bootVol] != nil {
		t.Fatalf("volumes %v", f.volumes)
	}
}

func TestVolumeCreateCouldNotTagIsKeptAndReported(t *testing.T) {
	f, c := setup(t)
	f.blockDenied = true
	sid, _ := withVolumes(t, f, c)
	f.blockDenied = false
	err := destroy(c, sid)
	if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), bootVol) || f.volumes[bootVol] == nil {
		t.Fatalf("err %v volumes %v", err, f.volumes)
	}
}

func TestDestroyKeepsACreatedVolumeNowUsedElsewhere(t *testing.T) {
	f, c := setup(t)
	sid, id := withVolumes(t, f, c)
	tags := f.volumes[bootVol].Tags
	f.volumes[bootVol] = attachedVol(bootVol, id, otherSrv)
	f.volumes[bootVol].Tags = tags
	err := destroy(c, sid)
	if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), attachedElse) {
		t.Fatalf("err %v", err)
	}
	f.free(bootVol)
	if err := destroy(c, sid); err != nil || f.volumes[bootVol] == nil {
		t.Fatalf("err %v volumes %v", err, f.volumes)
	}
}

func TestDestroyRefusesWhileAUserLocalVolumeIsAttached(t *testing.T) {
	f, c := setup(t)
	sid, id := withVolumes(t, f, c)
	f.servers["fr-par-1/"+id].Volumes["1"] = map[string]string{"id": spareVol, "volume_type": "l_ssd"}
	err := destroy(c, sid)
	if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), spareVol) || f.servers["fr-par-1/"+id].State == "deleted" {
		t.Fatalf("err %v", err)
	}
}

func TestDestroyReportsStuckVolumeAndRetryFinds(t *testing.T) {
	f, c := setup(t)
	sid, id := withVolumes(t, f, c)
	f.volumes[bootVol].detaching = 1000
	err := destroy(c, sid)
	if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), bootVol) {
		t.Fatalf("err %v", err)
	}
	if n := f.count("GET " + volPrefix + bootVol); n != volumeAttempts+1 {
		t.Fatalf("%d reads", n)
	}
	f.free(bootVol)
	if err := destroy(c, sid); err != nil {
		t.Fatal(err)
	}
	if len(f.volumes) != 0 || f.count("POST /instance/v1/zones/fr-par-1/servers/"+id+"/action") != 2 {
		t.Fatalf("volumes %v reqs %v", f.volumes, f.reqs)
	}
}

func TestDestroyWithoutBlockAccessKeepsTheServer(t *testing.T) {
	f, c := setup(t)
	sid, id := withVolumes(t, f, c)
	f.blockDenied = true
	err := destroy(c, sid)
	if status.Code(err) != codes.PermissionDenied || !strings.Contains(err.Error(), setBlock) {
		t.Fatalf("err %v", err)
	}
	if f.servers["fr-par-1/"+id].State == "deleted" {
		t.Fatal("terminated before the volumes were read")
	}
	f.mu.Lock()
	f.servers["fr-par-1/"+id].Volumes = nil
	f.mu.Unlock()
	if err := destroy(c, sid); err != nil {
		t.Fatalf("local disk only server: %v", err)
	}
}
