// Package fakeportainer is a read-only stand-in for the Portainer REST API,
// shaped from the documented stack and environment responses. Any request
// that is not a GET, or that lacks the API key header, is recorded.
package fakeportainer

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
)

// Fixture identifiers other packages assert on.
const (
	Key       = "ptr_fake-portainer-key"    //nolint:gosec // fixture value
	SecretVal = "portainer-db-secret-value" //nolint:gosec // fixture value
)

// Server is the fake. Create it with New and serve Handler.
type Server struct {
	mu       sync.Mutex
	requests []string
}

// New returns a fake with the default fixture.
func New() *Server { return &Server{} }

// Requests returns "METHOD path" for every request received.
func (s *Server) Requests() []string {
	// ref: e1db60f60c1e
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requests...)
}

// Violations returns every request that was not a GET.
func (s *Server) Violations() []string {
	var out []string
	for _, r := range s.Requests() {
		if !strings.HasPrefix(r, http.MethodGet+" ") {
			out = append(out, r)
		}
	}
	return out
}

const composeFile = "services:\n  web:\n    image: nginx:1.27\n    ports:\n      - \"8080:80\"\n    volumes:\n      - webdata:/usr/share/nginx/html\nvolumes:\n  webdata: {}\n"

const swarmFile = "services:\n  api:\n    image: ghcr.io/acme/api:2\n    deploy:\n      replicas: 3\n"

// Handler serves the fake API.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	write := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	guard := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			s.mu.Lock()
			s.requests = append(s.requests, r.Method+" "+r.URL.Path)
			s.mu.Unlock()
			if r.Method != http.MethodGet || r.Header.Get("X-API-Key") != Key {
				http.Error(w, `{"message":"unauthorized"}`, http.StatusUnauthorized)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("/api/endpoints", guard(func(w http.ResponseWriter, _ *http.Request) {
		write(w, []map[string]any{{"Id": 1, "Name": "primary"}, {"Id": 2, "Name": "edge-box"}})
	}))
	mux.HandleFunc("/api/stacks", guard(func(w http.ResponseWriter, _ *http.Request) {
		write(w, []map[string]any{
			{"Id": 10, "Name": "site", "Type": 2, "EndpointId": 1,
				"Env": []map[string]string{{"name": "DB_PASSWORD", "value": SecretVal}, {"name": "LOG_LEVEL", "value": "info"}}},
			{"Id": 11, "Name": "api", "Type": 1, "EndpointId": 2, "GitConfig": map[string]string{"URL": "https://github.com/acme/api"}},
			{"Id": 12, "Name": "kube-app", "Type": 3, "EndpointId": 2},
		})
	}))
	mux.HandleFunc("/api/stacks/{id}/file", guard(func(w http.ResponseWriter, r *http.Request) {
		body := composeFile
		if r.PathValue("id") == "11" {
			body = swarmFile
		}
		write(w, map[string]string{"StackFileContent": body})
	}))
	return mux
}
