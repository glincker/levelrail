package api

import (
	"net/http"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestFirewallSSHPortsApplyLive(t *testing.T) {
	t.Setenv(envFirewallSSHPorts, "2222")
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	put := func(body string) int {
		return serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/settings/runtime/"+runtimesettings.KeyFirewallSSHPorts, body)).Code
	}
	if got := rt.firewallSSHPorts(t.Context()); !slices.Equal(got, []int{2222}) {
		t.Fatalf("env seed = %v", got)
	}
	for _, body := range []string{
		`{"value":[],"confirm_weakening":true}`,
		`{"value":["70000"],"confirm_weakening":true}`,
		`{"value":["2200"]}`,
	} {
		if got := put(body); got != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", body, got)
		}
	}
	if got := put(`{"value":["2200"],"confirm_weakening":true}`); got != http.StatusOK {
		t.Fatalf("confirmed change = %d", got)
	}
	required := rt.hostFirewallRequired(t.Context())
	if !slices.Contains(required, hostFirewallPort{Port: 2200, Protocol: "tcp"}) || slices.Contains(required, hostFirewallPort{Port: 2222, Protocol: "tcp"}) {
		t.Errorf("required ports = %v, want the saved SSH port only", required)
	}
}
