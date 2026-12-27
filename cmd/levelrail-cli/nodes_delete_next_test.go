package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_NodesDeleteListsWhatWasOnTheNode(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		want   []string
	}{
		{"listed", http.StatusOK, []string{"app web", "database pg"}},
		{"list failed", http.StatusInternalServerError, []string{"warning: could not list"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deleted := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodDelete:
					deleted = true
					w.WriteHeader(http.StatusNoContent)
				case strings.HasSuffix(r.URL.Path, "/resources"):
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tc.status)
					_ = json.NewEncoder(w).Encode(apiclient.NodeResources{Resources: []apiclient.NodePlacedResource{
						{Kind: "app", Name: "web"}, {Kind: "database", Name: "pg"},
					}})
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()

			_, stderr := runCLIExpectOK(t, []string{"nodes", "delete", "nd_1", "--api-url", srv.URL})
			if !deleted {
				t.Fatal("node was not deleted")
			}
			for _, want := range tc.want {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr = %q, want %q", stderr, want)
				}
			}
		})
	}
}
