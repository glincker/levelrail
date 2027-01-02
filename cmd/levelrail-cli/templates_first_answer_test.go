package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// With --wait the deploy reports the first answer of the service an operator opens.
func TestRun_TemplatesDeployWaitPrintsFirstAnswer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		const healthy = `{"id":"new","status":"succeeded","outcome":"healthy"}`
		body := `[]`
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/v1/service-templates/"):
			body = `{"id":"wiki","compose":"services: {}"}`
		case r.Method == http.MethodPost:
			body = `{"app_id":"wiki","services":[{"name":"wiki-db"},{"name":"wiki-web","port":80,"domains":["wiki.example.com"]}]}`
		case strings.HasSuffix(r.URL.Path, "/first-answer"):
			if r.URL.Path != "/api/v1/apps/wiki-web/first-answer" || r.URL.Query().Get("since") == "" {
				t.Errorf("first answer asked as %s", r.URL)
			}
			body = `{"service":"wiki-web","path":"/login","status":"answered","took_ms":12000}`
		case strings.HasSuffix(r.URL.Path, "/deploys/new"):
			body = healthy
		case strings.HasSuffix(r.URL.Path, "/deploy-attempts"):
			body = `[` + healthy + `]`
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"templates", "deploy", "wiki", "--wait", "--timeout", "2s", "--api-url", srv.URL})
	if want := "first answer: wiki-web/login answered after 12s"; !strings.Contains(stdout, want) {
		t.Errorf("stdout lacks %q:\n%s", want, stdout)
	}
}
