package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestRun_AppsGitSourceSetSendsOnlySuppliedFlags(t *testing.T) {
	tests := []struct {
		name, path, query string
		args              []string
		want              map[string]any
	}{
		{
			name: "release trigger keeps build settings", path: "/api/v1/apps/web/git-source", query: "keep_unset=true",
			args: []string{"--repo", "https://github.com/org/web.git", "--branch", "main", "--trigger-mode", "release"},
			want: map[string]any{"repo_url": "https://github.com/org/web.git", "branch": "main", "trigger_mode": "release"},
		},
		{
			name: "trigger mode alone", path: "/api/v1/apps/web/git-source", query: "keep_unset=true",
			args: []string{"--trigger-mode", "push"},
			want: map[string]any{"trigger_mode": "push"},
		},
		{
			name: "one build flag keeps the others", path: "/api/v1/apps/web/git-source/build",
			args: []string{"--base-directory", "apps/api"},
			want: map[string]any{"build_type": "dockerfile", "build_path": "deploy/Dockerfile", "base_directory": "apps/api", "build_command": "", "publish_dir": ""},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var path, query string
			var body map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPut {
					path, query = r.URL.Path, r.URL.RawQuery
					_ = json.NewDecoder(r.Body).Decode(&body)
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(gitSourceResource{ServiceName: "web", BuildType: "dockerfile", BuildPath: "deploy/Dockerfile", BaseDirectory: "apps/web"})
			}))
			defer srv.Close()
			runCLIExpectOK(t, append([]string{"apps", "git-source", "set", "web", "--api-url", srv.URL}, tt.args...))
			if path != tt.path || query != tt.query || !reflect.DeepEqual(body, tt.want) {
				t.Errorf("request = %s?%s %v", path, query, body)
			}
		})
	}
}
