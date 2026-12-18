package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_NodesPressure(t *testing.T) {
	used, total, avail := 50.0, 200.0, 20.0
	seen := time.Now().Add(-90 * time.Second)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/nodes/resource-usage":
			_ = json.NewEncoder(w).Encode(apiclient.FleetResourceUsageResource{Nodes: []apiclient.NodeResourceUsageResource{
				{NodeID: "nd_1", Name: "edge", MemoryUsageBytes: &used, MemoryTotalBytes: &total, MemoryAvailableBytes: &avail, DiskUsedBytes: &used, DiskTotalBytes: &total},
			}})
		case "/api/v1/nodes":
			_ = json.NewEncoder(w).Encode([]apiclient.NodeResource{{ID: "nd_1", Name: "edge", Status: "ready", LastSeenAt: &seen}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"nodes", "pressure", "--api-url", srv.URL})
	for _, want := range []string{"edge", "ready", "25.0%", "90.0%", "1m"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout = %q, want %q", stdout, want)
		}
	}
}
