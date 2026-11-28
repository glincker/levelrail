package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/build"
)

func TestBuildDriverRunnersShowsCapabilitiesAndPick(t *testing.T) {
	rt := &Router{}
	rt.SetBuildRunnerNodes(func(context.Context) ([]build.NodeInfo, error) {
		return []build.NodeInfo{
			{ID: "a", Name: "old", AcceptsBuildWorkloads: true, Online: true},
			{ID: "b", Name: "new", AcceptsBuildWorkloads: true, Online: true, Drivers: []string{"buildkit", "ko"}, Elastic: true},
		}, nil
	})
	rec := httptest.NewRecorder()
	rt.handleListBuildRunners(rec, httptest.NewRequest(http.MethodGet, "/api/v1/builds/runners", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	var got buildRunnersResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Driver != build.DriverBuildKit {
		t.Fatalf("driver %q", got.Driver)
	}
	by := map[string]buildRunnerResource{}
	for _, r := range got.Runners {
		by[r.ID] = r
	}
	if len(by["b"].DriverViews) != 2 || by["b"].DriverViews[1].Name != "ko" || by["b"].DriverViews[1].Capabilities.PerStageCache {
		t.Fatalf("node b views %+v", by["b"].DriverViews)
	}
	if len(by["a"].DriverViews) != 1 || by["a"].DriverViews[0].Name != "buildkit" || !by["a"].DriverViews[0].Capabilities.Rootless {
		t.Fatalf("node a views %+v", by["a"].DriverViews)
	}
	if !by["a"].Picked || by["b"].Picked || !by["b"].Elastic {
		t.Fatalf("pick a=%v b=%v", by["a"].Picked, by["b"].Picked)
	}
}

func TestBuildDriverSkipReasonNamesMissingDriver(t *testing.T) {
	n := build.NodeInfo{ID: "a", AcceptsBuildWorkloads: true}
	if got := driverSkipReason(n, "ko"); got == "" {
		t.Fatal("expected a skip reason for ko on an older agent")
	}
	if got := driverSkipReason(n, "buildkit"); got != "" {
		t.Fatalf("unexpected %q", got)
	}
}
