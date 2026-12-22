package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestProvisionRefusesOnlyWhenCreateCapabilityIsOff(t *testing.T) {
	for _, tc := range []struct {
		name, checks string
		want         int
	}{
		{"off", "network", http.StatusConflict},
		{"partial", "credential_valid, network", http.StatusCreated},
		{"unknown", "quota", http.StatusCreated},
		{"enabled", "credential_valid", http.StatusCreated},
		{"undeclared", "", http.StatusCreated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, svc, cookie := fakecloudRouter(t, "tok-api-GATE-7731", 20) //nolint:gosec // fake value
			if tc.checks != "" {
				host := rt.cloudPlugins.(*fcHost)
				host.rec.Manifest = strings.Replace(host.rec.Manifest, "contract_version: 1", "contract_version: 2", 1) +
					"readiness:\n  capabilities:\n    - { id: servers_create_delete, needs: [ecs:RunInstances], checks: [" + tc.checks + "] }\n"
			}
			rec := fcProvision(rt, cookie, t, "edge-1")
			if rec.Code != tc.want {
				t.Fatalf("create = %d %s, want %d", rec.Code, rec.Body.String(), tc.want)
			}
			if tc.want != http.StatusConflict {
				return
			}
			if !strings.Contains(rec.Body.String(), "cannot create servers, it needs ecs:RunInstances") {
				t.Fatalf("body = %s", rec.Body.String())
			}
			rows, err := db.ListNodeProvisions(t.Context())
			if err != nil || len(rows) != 0 || svc.CreateCalls() != 0 {
				t.Fatalf("refusal left rows %+v (%v) and %d create calls", rows, err, svc.CreateCalls())
			}
		})
	}
}
