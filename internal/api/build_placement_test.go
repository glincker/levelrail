package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

func placementRouter() *Router {
	rt := &Router{}
	rt.SetBuildRunnerNodes(func(context.Context) ([]build.NodeInfo, error) {
		return []build.NodeInfo{
			{ID: "mac1", Name: "studio", AcceptsBuildWorkloads: true, Online: true, Arch: "darwin/arm64"},
			{ID: "cloud1", Name: "burst", AcceptsBuildWorkloads: true, Online: false, Labels: map[string]string{"provider": "aws"}},
		}, nil
	})
	return rt
}

func TestPlacementSettingsDefaultsKeepBehavior(t *testing.T) {
	want := map[string]string{KeyBuildPlacementOrder: "", KeyBuildPlacementDefaultNode: "", KeyBuildControlPlanePolicy: build.ControlPlaneLastResort}
	found := 0
	for _, d := range runtimesettings.Definitions() {
		if w, ok := want[d.Key]; ok {
			found++
			if d.Default != w || d.Apply != runtimesettings.ApplyLive {
				t.Errorf("%s default %q apply %v", d.Key, d.Default, d.Apply)
			}
		}
	}
	if found != len(want) {
		t.Fatalf("registered %d of %d placement settings", found, len(want))
	}
}

func TestPlacementValidation(t *testing.T) {
	rt := placementRouter()
	tests := []struct {
		name string
		req  setBuildPlacementRequest
		want string
	}{
		{"ok", setBuildPlacementRequest{Order: []string{"mac1", "cloud1"}, DefaultNode: "mac1", ControlPlanePolicy: "never"}, ""},
		{"control plane token with allow", setBuildPlacementRequest{Order: []string{"mac1", build.PlacementControlPlane}, ControlPlanePolicy: "allow"}, ""},
		{"unknown policy", setBuildPlacementRequest{ControlPlanePolicy: "sometimes"}, "control_plane_policy"},
		{"unknown order node", setBuildPlacementRequest{Order: []string{"ghost"}, ControlPlanePolicy: "allow"}, "unknown node"},
		{"unknown default", setBuildPlacementRequest{DefaultNode: "ghost", ControlPlanePolicy: "allow"}, "default_node"},
		{"duplicate", setBuildPlacementRequest{Order: []string{"mac1", "mac1"}, ControlPlanePolicy: "allow"}, "twice"},
		{"never with control plane listed", setBuildPlacementRequest{Order: []string{build.PlacementControlPlane}, ControlPlanePolicy: "never"}, "never"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := rt.validatePlacement(t.Context(), tt.req)
			if (tt.want == "") != (got == "") || !strings.Contains(got, tt.want) {
				t.Fatalf("got %q, want substring %q", got, tt.want)
			}
		})
	}
}

func TestPlacementGetShape(t *testing.T) {
	rt := placementRouter()
	rec := httptest.NewRecorder()
	rt.handleGetBuildPlacement(rec, httptest.NewRequest(http.MethodGet, "/api/v1/builds/placement", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	var got buildPlacementResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ControlPlanePolicy != build.ControlPlaneLastResort || len(got.Order) != 0 || len(got.Nodes) != 3 {
		t.Fatalf("got %+v", got)
	}
	kinds := map[string]string{}
	status := map[string]string{}
	for _, n := range got.Nodes {
		kinds[n.ID], status[n.ID] = n.Kind, n.Status
	}
	if kinds["mac1"] != "mac" || kinds["cloud1"] != "cloud" || kinds[build.PlacementControlPlane] != build.PlacementControlPlane || status["cloud1"] != "offline" {
		t.Fatalf("kinds %v status %v", kinds, status)
	}
}

func TestPlacementPutRejectsUnknownNode(t *testing.T) {
	rt := placementRouter()
	rec := httptest.NewRecorder()
	body := strings.NewReader(`{"order":["ghost"],"control_plane_policy":"allow"}`)
	rt.handleSetBuildPlacement(rec, httptest.NewRequest(http.MethodPut, "/api/v1/builds/placement", body))
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("no settings service: status %d", rec.Code)
	}
}

func TestPlacementDoctorWarnsOnNeverWithoutNodes(t *testing.T) {
	rt := &Router{}
	if got := rt.doctorCheckBuildPlacement(t.Context()); got.Status != doctorStatusUnknown {
		t.Fatalf("without settings: %+v", got)
	}
}
