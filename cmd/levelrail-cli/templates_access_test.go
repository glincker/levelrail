package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func templateSetupServer(t *testing.T, access, gate string, calls *[]string) *httptest.Server {
	t.Helper()
	replies := map[string]string{
		"GET /api/v1/apps/blog/compose":                 `{"app_id":"blog","services":[{"key":"db","name":"blog-db"},{"key":"web","name":"blog-web"}]}`,
		"GET /api/v1/apps/blog-db":                      `{"name":"blog-db","template_id":"tpl"}`,
		"GET /api/v1/apps/blog-web":                     `{"name":"blog-web","template_id":"tpl","domains":["blog.example.com"],"env":{"ADMIN_USER":"root"},"secret_env":["ADMIN_PASSWORD"]}`,
		"GET /api/v1/service-templates/tpl":             `{"id":"tpl","access":` + access + `,"mail":{"services":["web"],"env":{"H":"{host}"},"source":"https://example.test"}}`,
		"GET /api/v1/apps/blog-web/login-gate":          gate,
		"POST /api/v1/apps/blog-web/setup-hold/release": `{"app":"blog-web","enabled":false}`,
		"GET /api/v1/apps/blog-web/email":               `{"attached":false,"env_vars":[]}`,
		"POST /api/v1/apps/blog/compose":                `{"app_id":"blog","services":[{"name":"blog-web"}],"notices":[{"level":"warning","message":"check its login"}],"setup":{"service":"blog-web","held":true}}`,
		"POST /api/v1/service-templates/tpl/install":    `{"app_id":"blog","services":[{"name":"blog-web"}],"setup":{"service":"blog-web","held":true,"mail_services":["blog-web"]}}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.Path
		body, _ := io.ReadAll(r.Body)
		*calls = append(*calls, key+" "+string(body))
		reply, ok := replies[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			reply = `{"error":"not found"}`
		}
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestTemplatesLogin_SetupState(t *testing.T) {
	for name, tc := range map[string]struct {
		access, gate string
		want         []string
	}{
		"held first visitor": {
			`{"kind":"first_visitor","service":"web","path":"/setup","source":"https://example.test"}`,
			`{"enabled":true,"setup_hold":true,"warnings":["published_ports are reachable without signing in"]}`,
			[]string{"https://blog.example.com/setup", "closed for setup", "--release", "published_ports", "apps email attach blog-web"},
		},
		"open first visitor": {
			`{"kind":"first_visitor","service":"web","source":"https://example.test"}`, `{"enabled":false}`,
			[]string{"Whoever opens it first becomes the administrator"},
		},
		"open default login": {
			`{"kind":"default","service":"web","username":"admin","password":"admin","source":"https://example.test"}`, `{"enabled":false}`,
			[]string{"Anyone who knows the default login can sign in"},
		},
		"generated": {
			`{"kind":"generated","service":"web","username_env":"ADMIN_USER","password_env":"ADMIN_PASSWORD","source":"https://example.test"}`, `{"enabled":false}`,
			[]string{"user:  root", "secret ADMIN_PASSWORD", "--reveal"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			var calls []string
			srv := templateSetupServer(t, tc.access, tc.gate, &calls)
			stdout, _ := runCLIExpectOK(t, []string{"templates", "login", "blog", "--api-url", srv.URL, "--token", "t"})
			for _, want := range tc.want {
				if !strings.Contains(stdout, want) {
					t.Errorf("output misses %q:\n%s", want, stdout)
				}
			}
			if strings.Contains(strings.Join(calls, "\n"), "/release") {
				t.Error("showing the login opened the app")
			}
		})
	}
}

func TestTemplatesInstall_MailHoldAndRelease(t *testing.T) {
	var calls []string
	srv := templateSetupServer(t, `{"kind":"first_visitor","service":"web","source":"https://example.test"}`, `{"enabled":false}`, &calls)
	stdout, _ := runCLIExpectOK(t, []string{"templates", "install", "tpl", "--mail-provider", "prov_1", "--mail-from", "a@b.co", "--no-hold", "--api-url", srv.URL, "--token", "t"})
	for _, want := range []string{"closed for setup", "mail connected: blog-web", "templates login blog"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output misses %q:\n%s", want, stdout)
		}
	}
	sent := strings.Join(calls, "\n")
	if !strings.Contains(sent, `"mail":{"provider_id":"prov_1","from":"a@b.co"}`) || !strings.Contains(sent, `"hold_setup":false`) {
		t.Errorf("install body: %s", sent)
	}
	runCLIExpectOK(t, []string{"templates", "login", "blog", "--release", "--api-url", srv.URL, "--token", "t"})
	if !strings.Contains(strings.Join(calls, "\n"), "POST /api/v1/apps/blog-web/setup-hold/release") {
		t.Error("--release did not call the release route")
	}
}

func TestTemplatesDeploy_PrintsSetup(t *testing.T) {
	var calls []string
	srv := templateSetupServer(t, `{"kind":"first_visitor","service":"web","source":"https://example.test"}`, `{"enabled":false}`, &calls)
	stdout, _ := runCLIExpectOK(t, []string{"templates", "deploy", "tpl", "--name", "blog", "--api-url", srv.URL, "--token", "t"})
	for _, want := range []string{"closed for setup", "warning: check its login", "templates login blog"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output misses %q:\n%s", want, stdout)
		}
	}
}
