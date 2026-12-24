package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestNodesShowServerLifecycle(t *testing.T) {
	since := time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC)
	node := nodeResource{ID: "nd_1", Name: "web-1", Status: "offline", Lifecycle: &apiclient.ServerLifecycle{
		State: "deleting", Since: &since, ProviderAnswer: "the provider accepted the delete", ProvisionID: "npv_linked",
	}}
	failed := &apiclient.ServerLifecycle{State: "delete_failed", Reason: "hetzner did not confirm server 7", NextStep: "nodes provisions destroy npv_lost"}
	provisions := []nodeProvisionResource{
		{ID: "npv_linked", Name: "web-1", Lifecycle: node.Lifecycle},
		{ID: "npv_lost", Name: "web-2", Provider: "hetzner", Lifecycle: failed},
		{ID: "npv_new", Name: "web-3", Lifecycle: &apiclient.ServerLifecycle{State: "creating"}},
		{ID: "npv_old", Name: "web-4", Lifecycle: &apiclient.ServerLifecycle{State: "deleted"}},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/nodes":
			_ = json.NewEncoder(w).Encode([]nodeResource{node})
		case "/api/v1/node-provisions":
			_ = json.NewEncoder(w).Encode(provisions)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"nodes", "list", "--api-url", srv.URL})
	for _, want := range []string{"STATE", "deleting since 2026-08-15T00:00:00Z: the provider accepted the delete", "npv_lost", "delete failed", "did not confirm server 7", "nodes provisions destroy npv_lost", "npv_new"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("list misses %q:\n%s", want, stdout)
		}
	}
	for _, not := range []string{"npv_linked", "npv_old"} {
		if strings.Contains(stdout, not) {
			t.Errorf("list must not repeat %q:\n%s", not, stdout)
		}
	}

	var one bytes.Buffer
	node.Lifecycle = failed
	printNodeHuman(&one, "lr", node)
	for _, want := range []string{"state:                   delete failed", "lr nodes provisions destroy npv_lost"} {
		if !strings.Contains(one.String(), want) {
			t.Errorf("get misses %q:\n%s", want, one.String())
		}
	}
}

func TestNodesUncordonSaysAppsStayAway(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(nodeResource{ID: "nd_1", Schedulable: true})
	}))
	defer srv.Close()
	stdout, _ := runCLIExpectOK(t, []string{"nodes", "uncordon", "nd_1", "--api-url", srv.URL})
	if !strings.Contains(stdout, "do not move back by themselves") || !strings.Contains(stdout, "nodes undrain nd_1 --bring-back") {
		t.Errorf("stdout = %q, want the note about moved apps", stdout)
	}
}
