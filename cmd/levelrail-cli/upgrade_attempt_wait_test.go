package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_UpgradeAttemptActionWait(t *testing.T) {
	old := apiclient.SelfUpgradeAttempt{ID: "su-1", ToVersion: "v1.1.0", Outcome: "failed"}
	cases := []struct {
		name    string
		action  []string
		next    *apiclient.SelfUpgradeAttempt
		timeout string
		code    int
	}{
		{"retry rides out restart", []string{"retry", "su-1"}, &apiclient.SelfUpgradeAttempt{ID: "su-2", ToVersion: "v1.1.0", Outcome: "succeeded"}, "30s", exitOK},
		{"retry rolled back", []string{"retry", "su-1"}, &apiclient.SelfUpgradeAttempt{ID: "su-2", ToVersion: "v1.1.0", Outcome: "rolled_back"}, "30s", exitDeployFailed},
		{"rollback restored", []string{"rollback", "su-1", "--yes"}, &apiclient.SelfUpgradeAttempt{ID: "su-2", ToVersion: "v1.0.0", Outcome: "rolled_back"}, "30s", exitOK},
		{"attempt never seen", []string{"retry", "su-1"}, nil, "200ms", exitDeployTimeout},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var lists atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodPost {
					w.WriteHeader(http.StatusAccepted)
					_ = json.NewEncoder(w).Encode(map[string]string{"status": "started", "target_version": "v1.1.0", "version": "v1.0.0"})
					return
				}
				list := apiclient.SelfUpgradeAttempts{Attempts: []apiclient.SelfUpgradeAttempt{old}}
				switch n := lists.Add(1); {
				case n == 2:
					w.WriteHeader(http.StatusBadGateway)
					return
				case n > 2 && tc.next != nil:
					list.Attempts = append([]apiclient.SelfUpgradeAttempt{*tc.next}, old)
				}
				_ = json.NewEncoder(w).Encode(list)
			}))
			defer srv.Close()
			args := append([]string{"upgrade"}, tc.action...)
			args = append(args, "--wait", "--timeout", tc.timeout, "--api-url", srv.URL)
			var out, errOut bytes.Buffer
			if code := run("levelrail-cli-test", args, &out, &errOut, envMap()); code != tc.code {
				t.Errorf("exit = %d, want %d (%s %s)", code, tc.code, out.String(), errOut.String())
			}
		})
	}
}
