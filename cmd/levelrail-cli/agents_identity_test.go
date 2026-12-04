package main

import (
	"net/http"
	"testing"
)

func TestAgentsIdentityRequest(t *testing.T) {
	tests := []struct {
		sub          string
		rest         []string
		method, path string
	}{
		{"list", nil, http.MethodGet, "/api/v1/agents"},
		{"show", []string{"agt_1"}, http.MethodGet, "/api/v1/agents/agt_1"},
		{"revoke", []string{"agt_1"}, http.MethodPost, "/api/v1/agents/agt_1/revoke"},
		{"production", []string{"approve", "agt_1"}, http.MethodPost, "/api/v1/agents/agt_1/production"},
	}
	for _, tc := range tests {
		method, path, _, err := agentsIdentityRequest(tc.sub, tc.rest, map[string]any{})
		if err != nil || method != tc.method || path != tc.path {
			t.Errorf("%s = %s %s %v", tc.sub, method, path, err)
		}
	}
	if _, _, _, err := agentsIdentityRequest("create", nil, map[string]any{"name": "", "client_kind": ""}); err == nil {
		t.Error("create without name must fail")
	}
}
