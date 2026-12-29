package mcptools

import (
	"io"
	"net/http"
	"slices"
	"testing"
)

func TestResumeTools(t *testing.T) {
	var posted []string
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posted = append(posted, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		body := `{"name":"dns","running":true,"health":"healthy","id":"d1","state":"pending"}`
		if r.Method == http.MethodGet {
			body = `{"name":"dns","running":false,"health":"unhealthy"}`
		}
		_, _ = io.WriteString(w, body)
	})
	var plugin restartPluginOutput
	decodeStructured(t, call(t, session, "restart_plugin", map[string]any{"name": "dns"}), &plugin)
	var delivery replayDeliveryOutput
	decodeStructured(t, call(t, session, "replay_event_webhook_delivery", map[string]any{"delivery_id": "d1"}), &delivery)

	want := []string{
		"/api/v1/plugins/dns/restart",
		"/api/v1/event-webhook-deliveries/d1/replay",
	}
	if !slices.Equal(posted, want) {
		t.Fatalf("calls = %v, want %v", posted, want)
	}
	if !plugin.Running || delivery.ID != "d1" {
		t.Fatalf("results = %+v %+v", plugin, delivery)
	}
}

func TestRestartPluginRefusesHealthy(t *testing.T) {
	posts := 0
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts++
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"name":"dns","running":true,"health":"healthy"}`)
	})
	if res := call(t, session, "restart_plugin", map[string]any{"name": "dns"}); !res.IsError || posts != 0 {
		t.Fatalf("error = %v, posts = %d", res.IsError, posts)
	}
}

func TestResumeTools_Surface403(t *testing.T) {
	assertToolsSurface403(t, []toolCase{
		{tool: "restart_plugin", args: map[string]any{"name": "dns"}},
		{tool: "replay_event_webhook_delivery", args: map[string]any{"delivery_id": "d1"}},
	})
}

func TestResumeTools_Abilities(t *testing.T) {
	for tool, need := range map[string]string{
		"restart_plugin":                abilityRoot,
		"replay_event_webhook_delivery": abilityRoot,
	} {
		meta, ok := Lookup(tool)
		if !ok {
			t.Fatalf("%s is not classified", tool)
		}
		if got := requiredAbilities(tool, meta); !slices.Equal(got, []string{need}) {
			t.Errorf("%s: abilities %v, want %s", tool, got, need)
		}
		if abilityAllows([]string{abilityRead, abilityWrite, abilityDeploy}, tool, meta) {
			t.Errorf("%s is open to a plain write token", tool)
		}
	}
}
