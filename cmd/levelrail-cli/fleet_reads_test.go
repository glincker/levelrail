package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFleetReadCommands(t *testing.T) {
	bodies := map[string]string{
		"/api/v1/apps-autoscale":        `{"apps":{"web":{"app":"web","max_replicas":5}}}`,
		"/api/v1/apps-feature-flags":    `{"apps":{"web":[{"id":"f1","key":"beta"}]}}`,
		"/api/v1/apps-form-submissions": `{"submissions":[{"id":1,"app":"web","form":"contact","fields":{"name":"a"}}],"denied":false,"unreadable":["shop"]}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(bodies[r.URL.Path]))
	}))
	defer srv.Close()

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"apps", "autoscale", "list"}, "web"},
		{[]string{"flags", "list"}, "beta"},
		{[]string{"forms", "recent"}, "web/contact"},
		{[]string{"forms", "recent"}, "could not be read in: shop"},
	} {
		out, _ := runCLIExpectOK(t, append(tc.args, "--api-url", srv.URL))
		if !strings.Contains(out, tc.want) {
			t.Errorf("%v = %q, want %q", tc.args, out, tc.want)
		}
	}
}
