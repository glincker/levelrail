package e2e

import (
	"net/http"
	"testing"
	"time"
)

// Deleting an expired app needs delete_enabled and at least an hour of grace,
// so a short expiry is proven by the stop it causes.
func TestAppExpiry_Live(t *testing.T) {
	cp := startLiveCP(t)
	doomed, kept := cp.name("exp-gone"), cp.name("exp-keep")
	for _, app := range []string{doomed, kept} {
		cp.createApp(t, app, nil)
		cp.waitAppReady(t, app)
	}
	cp.must(t, http.MethodPut, "/api/v1/apps/"+doomed+"/expiry", map[string]any{
		"expires_at": time.Now().Add(30 * time.Second).UTC().Format(time.RFC3339), "delete_data": false,
	}, nil)

	state := func(app string) string {
		var out struct {
			State string `json:"state"`
		}
		cp.must(t, http.MethodGet, "/api/v1/apps/"+app+"/expiry", nil, &out)
		return out.State
	}
	liveEventually(t, 3*time.Minute, "the expired app to be stopped", func() (bool, string) {
		s, id := state(doomed), liveRunningContainer(t, doomed)
		return s == "stopped" && id == "", "state " + s + ", container " + id
	})

	if s := state(kept); s != "none" {
		t.Errorf("other app expiry state = %q, want none", s)
	}
	if liveRunningContainer(t, kept) == "" {
		t.Error("the app without an expiry was stopped too")
	}
	cp.waitAppReady(t, kept)
}
