package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestRun_List_TagFilter(t *testing.T) {
	cases := []struct {
		name string
		args []string
		tags []string
		env  string
	}{
		{"apps repeat", []string{"apps", "list", "--tag", "a", "--tag", "b"}, []string{"a", "b"}, ""},
		{"apps environment", []string{"apps", "list", "--tag", "a", "--environment", "prod"}, []string{"a"}, "prod"},
		{"apps paged", []string{"apps", "list", "--tag", "a", "--max-items", "1"}, []string{"a"}, ""},
		{"databases", []string{"databases", "list", "--tag", "a", "--environment", "prod"}, []string{"a"}, "prod"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if !slices.Equal(q["tag"], tc.tags) || q.Get("environment") != tc.env {
					t.Errorf("query = %q, want tags %v environment %q", r.URL.RawQuery, tc.tags, tc.env)
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode([]any{})
			}))
			defer srv.Close()
			runCLIExpectOK(t, append(tc.args, "--api-url", srv.URL, "--json"))
		})
	}
}
