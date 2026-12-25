package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	loginUser = "generated-admin-user"
	loginPass = "generated-admin-password-0123456789"
	loginDB   = "generated-database-password-987654"
	loginRoot = "generated-root-password-456789"
)

const loginCompose = `services:
  web:
    environment:
      ADMIN_USERNAME: $SERVICE_USER_ADMIN
      ADMIN_PASSWORD: $SERVICE_PASSWORD_ADMIN
      DB_PASSWORD: $SERVICE_PASSWORD_DB
      SESSION_PASSWORD: $SERVICE_PASSWORD_64_SESSION
  db:
    environment:
      POSTGRES_PASSWORD: $SERVICE_PASSWORD_DB
      MYSQL_ROOT_PASSWORD: $SERVICE_PASSWORD_MYSQLROOT
      BACKUP_PASSWORD: $SERVICE_PASSWORD_BACKUP
`

type loginServer struct {
	domain   string
	template string
	refuse   bool
	totp     bool
	noURL    bool
	noPort   bool
}

func (s loginServer) start(t *testing.T) *httptest.Server {
	t.Helper()
	values := map[string]string{"ADMIN_USERNAME": loginUser, "ADMIN_PASSWORD": loginPass, "DB_PASSWORD": loginDB, "MYSQL_ROOT_PASSWORD": loginRoot, "BACKUP_PASSWORD": loginRoot}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		enc := json.NewEncoder(w)
		switch p := r.URL.Path; {
		case p == "/api/v1/apps/shop/compose":
			_ = enc.Encode(map[string]any{"app_id": "shop", "phase": "running", "template_id": s.template,
				"services": []map[string]any{{"key": "db", "name": "shop-db"}, {"key": "web", "name": "shop-web"}}})
		case p == "/api/v1/apps/shop-web":
			app := map[string]any{"name": "shop-web", "secret_env": []string{"ADMIN_PASSWORD", "ADMIN_USERNAME", "DB_PASSWORD", "SESSION_PASSWORD"}}
			if !s.noPort {
				app["port"] = 80
			}
			if s.domain != "" {
				app["domains"] = []string{s.domain}
			} else if !s.noURL {
				app["fallback_url"] = "http://shop.203-0-113-7.sslip.io"
			}
			_ = enc.Encode(app)
		case p == "/api/v1/apps/shop-db":
			db := map[string]any{"name": "shop-db", "secret_env": []string{"BACKUP_PASSWORD", "MYSQL_ROOT_PASSWORD", "POSTGRES_PASSWORD"}}
			if !s.noURL {
				db["fallback_url"] = "http://shop-db.203-0-113-7.sslip.io"
			}
			_ = enc.Encode(db)
		case p == "/api/v1/apps/plain":
			_ = enc.Encode(map[string]any{"name": "plain", "secret_env": []string{"API_KEY"}})
		case p == "/api/v1/service-templates/demo":
			_ = enc.Encode(map[string]any{"id": "demo", "compose": loginCompose, "description": "Sign in as admin.\x1b[2J"})
		case strings.HasSuffix(p, "/reveal"):
			if s.refuse {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":"this app's owner made its secrets write-only","code":"app_write_only"}`))
				return
			}
			var req struct {
				StepUp *apiclient.StepUpProof `json:"step_up"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if s.totp && (req.StepUp == nil || req.StepUp.Code == "") {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":"code","code":"step_up_code_required"}`))
				return
			}
			key := strings.Split(p, "/")[6]
			_ = enc.Encode(apiclient.RevealResult{Key: key, Value: values[key]})
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestTemplatesLogin(t *testing.T) {
	ok := loginServer{domain: "shop.example.com", template: "demo"}
	cases := []struct {
		name      string
		server    loginServer
		args      []string
		answers   []string
		exit      int
		want      []string
		absent    []string
		wantAsked int
	}{
		{name: "names only", server: ok, args: []string{"shop"},
			want:   []string{"https://shop.example.com", "shop-web/ADMIN_USERNAME", "shop-web/ADMIN_PASSWORD", "running", "Sign in as admin.", "chosen by name"},
			absent: []string{loginUser, loginPass, loginDB, "DB_PASSWORD", "SESSION_PASSWORD", "POSTGRES", "\x1b"}},
		{name: "reveal with one prompt", server: ok, args: []string{"shop", "--reveal"}, answers: []string{"pw"}, wantAsked: 1,
			want: []string{loginUser, loginPass, "changed since install"}, absent: []string{loginDB}},
		{name: "policy refuses", server: loginServer{domain: "shop.example.com", template: "demo", refuse: true}, args: []string{"shop", "--reveal"},
			answers: []string{"pw"}, wantAsked: 1, exit: exitAPIError,
			want:   []string{"https://shop.example.com", "shop-web/ADMIN_PASSWORD", "write-only"},
			absent: []string{loginUser, loginPass}},
		{name: "two-factor shows one value", server: loginServer{template: "demo", totp: true}, args: []string{"shop", "--reveal"},
			answers: []string{"pw", "123456"}, wantAsked: 2,
			want: []string{loginPass, "--key NAME"}, absent: []string{loginUser}},
		{name: "one named key", server: ok, args: []string{"shop", "--reveal", "--key", "ADMIN_USERNAME"}, answers: []string{"pw"}, wantAsked: 1,
			want: []string{loginUser}, absent: []string{loginPass}},
		{name: "no domain", server: loginServer{template: "demo"}, args: []string{"shop"},
			want: []string{"http://shop.203-0-113-7.sslip.io (no domain set)", "shop-web/ADMIN_PASSWORD"}, absent: []string{loginPass, "shop-db", "MYSQL", "BACKUP"}},
		{name: "no address keeps to services with a port", server: loginServer{template: "demo", noURL: true}, args: []string{"shop", "--reveal"}, answers: []string{"pw"}, wantAsked: 1,
			want: []string{"address: none", loginPass}, absent: []string{"shop-db", loginRoot}},
		{name: "no address and no port", server: loginServer{template: "demo", noURL: true, noPort: true}, args: []string{"shop", "--reveal"},
			want: []string{"no generated login found"}, absent: []string{"shop-db", "ADMIN_PASSWORD", loginPass, loginRoot}},
		{name: "not a template app", server: ok, args: []string{"plain", "--reveal"}, exit: exitValidation,
			want: []string{"no template is recorded"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := tc.server.start(t)
			asked := stubPrompts(t, tc.answers...)
			var stdout, stderr bytes.Buffer
			args := append([]string{"templates", "login", "--api-url", srv.URL}, tc.args...)
			if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != tc.exit {
				t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, tc.exit, stdout.String(), stderr.String())
			}
			all := stdout.String() + stderr.String()
			for _, w := range tc.want {
				if !strings.Contains(all, w) {
					t.Errorf("missing %q in %q", w, all)
				}
			}
			for _, a := range tc.absent {
				if strings.Contains(all, a) {
					t.Errorf("output must not contain %q: %q", a, all)
				}
			}
			if len(*asked) != tc.wantAsked {
				t.Errorf("prompts = %v, want %d", *asked, tc.wantAsked)
			}
		})
	}
}

func TestTemplatesLogin_OutputFormatsAndNoTerminal(t *testing.T) {
	srv := loginServer{domain: "shop.example.com", template: "demo"}.start(t)
	for _, format := range []string{"json", "yaml", "ndjson", "text"} {
		stdout, stderr := runCLIExpectOK(t, []string{"templates", "login", "shop", "--output", format, "--api-url", srv.URL})
		for _, secret := range []string{loginUser, loginPass, loginDB} {
			if strings.Contains(stdout+stderr, secret) {
				t.Fatalf("%s output leaked a value: %q", format, stdout)
			}
		}
	}

	prev := promptHidden
	promptHidden = func(io.Writer, string) (string, error) { return "", errors.New("needs a terminal") }
	t.Cleanup(func() { promptHidden = prev })
	var stdout, stderr bytes.Buffer
	if got := run("levelrail-cli-test", []string{"templates", "login", "shop", "--reveal", "--json", "--api-url", srv.URL}, &stdout, &stderr, envMap()); got == exitOK {
		t.Fatal("reveal without a terminal must fail")
	}
	var res templateLoginResult
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
		t.Fatalf("stdout is not one JSON document: %v: %q", err, stdout.String())
	}
	if len(res.Login) != 2 || !strings.Contains(res.RevealError, "needs a terminal") {
		t.Fatalf("result = %+v", res)
	}
}

func TestLooksLikeLogin(t *testing.T) {
	cases := []struct {
		key, kind string
		want      bool
	}{
		{"ADMIN_PASSWORD", "PASSWORD", true},
		{"ADMIN_SECRET", "PASSWORD", true},
		{"MINIO_ACCESS_KEY", "USER", true},
		{"AUTHELIA_IDENTITY_VALIDATION_RESET_PASSWORD_JWT_SECRET", "PASSWORD", false},
		{"MAILER_SMTP_PASSWORD", "PASSWORD", false},
		{"MYSQL_ROOT_PASSWORD", "PASSWORD", false},
		{"MINIO_ROOT_USER", "USER", true},
		{"MINIO_ROOT_PASSWORD", "PASSWORD", true},
		{"PASSWORD_SALT", "PASSWORD", false},
		{"PASSWORD_RESET_SECRET", "PASSWORD", false},
		{"SERVICE_PASSWORD_ROOT", "PASSWORD", false},
	}
	for _, tc := range cases {
		if got := looksLikeLogin(tc.key, tc.kind); got != tc.want {
			t.Errorf("looksLikeLogin(%q, %q) = %v, want %v", tc.key, tc.kind, got, tc.want)
		}
	}
}
