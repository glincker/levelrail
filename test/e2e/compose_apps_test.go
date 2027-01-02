package e2e

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

type liveStack struct {
	Phase    string `json:"phase"`
	Services []struct {
		Key   string `json:"key"`
		Ready string `json:"ready"`
	} `json:"services"`
}

func (s liveStack) ready(key string) string {
	for _, svc := range s.Services {
		if svc.Key == key {
			return svc.Ready
		}
	}
	return ""
}

func liveStackYAML(dbCheck string) string {
	return strings.ReplaceAll(`services:
  db:
    image: `+liveImage+`
    healthcheck:
      test: ["CMD", "DBCHECK"]
      interval: 1s
      timeout: 2s
      retries: 2
  web:
    image: `+liveImage+`
    depends_on:
      db:
        condition: service_healthy
`, "DBCHECK", dbCheck)
}

func liveDeployStack(t *testing.T, cp *liveCP, app, yaml string) {
	t.Helper()
	code, body := cp.do(t, http.MethodPost, "/api/v1/apps/"+app+"/compose", "application/yaml", []byte(yaml))
	if code < 200 || code > 299 {
		t.Fatalf("deploy stack %s: status %d: %s", app, code, body)
	}
}

func TestComposeApps_Live(t *testing.T) {
	cp := startLiveCP(t)
	tests := []struct {
		name, base, check string
		healthy           bool
	}{
		{"passing healthcheck lets the dependent run", "cmp-ok", "true", true},
		{"failing healthcheck holds the dependent back", "cmp-bad", "false", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := cp.name(tt.base)
			liveDeployStack(t, cp, app, liveStackYAML(tt.check))
			var stack liveStack
			liveEventually(t, liveDeployWait, "the stack to settle", func() (bool, string) {
				stack = liveStack{}
				cp.must(t, http.MethodGet, "/api/v1/apps/"+app+"/compose", nil, &stack)
				if tt.healthy {
					return stack.Phase == "running", stack.Phase
				}
				if stack.ready("web") == "True" {
					t.Fatalf("web became ready while db cannot pass its healthcheck: %+v", stack)
				}
				return stack.ready("db") == "False", stack.ready("db")
			})
			if tt.healthy {
				if stack.ready("db") != "True" || stack.ready("web") != "True" {
					t.Errorf("services = %+v, want both ready", stack.Services)
				}
				return
			}
			// db has been reported unhealthy; web must stay held for a while.
			window := time.After(15 * time.Second)
			liveEventually(t, 30*time.Second, "the gate to hold", func() (bool, string) {
				stack = liveStack{}
				cp.must(t, http.MethodGet, "/api/v1/apps/"+app+"/compose", nil, &stack)
				if stack.ready("web") == "True" || stack.Phase == "running" {
					t.Fatalf("gate did not hold: %+v", stack)
				}
				select {
				case <-window:
					return true, ""
				default:
					return false, "watching"
				}
			})
		})
	}
}
