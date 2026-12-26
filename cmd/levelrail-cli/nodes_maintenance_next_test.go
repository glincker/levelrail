package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_NodesMaintenanceEmptyListPrintsAddCommand(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.NodeMaintenanceList{})
	}))
	defer srv.Close()

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"nodes", "maintenance", "list", "nd_1", "--api-url", srv.URL}, "nodes maintenance add nd_1 --for 2h"},
		{[]string{"nodes", "maintenance", "list", "--api-url", srv.URL}, "nodes maintenance add <id> --for 2h"},
	} {
		stdout, _ := runCLIExpectOK(t, tc.args)
		if !strings.Contains(stdout, tc.want) {
			t.Errorf("stdout = %q, want %q", stdout, tc.want)
		}
	}
}
