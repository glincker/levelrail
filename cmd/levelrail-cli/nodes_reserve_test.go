package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_NodesReserveSet(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody struct {
		CPUMilli    int64 `json:"cpu_milli"`
		MemoryBytes int64 `json:"memory_bytes"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.NodeReservations{
			NodeID:       "n1",
			Reservations: []apiclient.NodeCapacityReservation{{Purpose: "os", CPUMilli: gotBody.CPUMilli, MemoryBytes: gotBody.MemoryBytes}},
			CPUMilli:     gotBody.CPUMilli, MemoryBytes: gotBody.MemoryBytes, MaxPercent: 50,
		})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"nodes", "reserve", "set", "n1", "os", "--cpu-milli", "500", "--memory-mib", "256", "--api-url", srv.URL})

	if gotMethod != http.MethodPut || gotPath != "/api/v1/nodes/n1/reservations/os" {
		t.Errorf("request = %s %s, want PUT /api/v1/nodes/n1/reservations/os", gotMethod, gotPath)
	}
	if gotBody.CPUMilli != 500 || gotBody.MemoryBytes != 256*bytesPerMiB {
		t.Errorf("body = %+v, want 500m and 256 MiB in bytes", gotBody)
	}
	if !strings.Contains(stdout, "500m CPU") || !strings.Contains(stdout, "256 MiB") || !strings.Contains(stdout, "limit 50%") {
		t.Errorf("stdout = %q, want reservation row and total", stdout)
	}
}

func TestPrintInbox_RunbookFlag(t *testing.T) {
	items := []apiclient.InboxItem{
		{ID: "a1", RuleName: "high cpu", Event: "firing", Runbook: "https://wiki/cpu"},
		{ID: "a2", RuleName: "disk", Event: "resolved", Runbook: "https://wiki/disk"},
		{ID: "a3", RuleName: "mem", Event: "firing"},
	}
	tests := []struct {
		name        string
		withRunbook bool
		want, deny  []string
	}{
		{"flag on prints firing runbooks only", true, []string{"Runbook for high cpu (a1):\nhttps://wiki/cpu"}, []string{"wiki/disk", "Runbook for mem"}},
		{"flag off prints none", false, nil, []string{"Runbook for", "wiki/cpu"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			printInbox(&out, items, tt.withRunbook)
			for _, w := range tt.want {
				if !strings.Contains(out.String(), w) {
					t.Errorf("output missing %q: %s", w, out.String())
				}
			}
			for _, d := range tt.deny {
				if strings.Contains(out.String(), d) {
					t.Errorf("output has %q: %s", d, out.String())
				}
			}
		})
	}
}
