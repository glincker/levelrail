package nginxconf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/iac"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

func options(o Options) Options {
	o.MaxHeaderRules = trafficpolicy.LimitsFromEnv(func(string) string { return "" }).MaxHeaderRules
	o.Valid = func(name string, data []byte) bool {
		docs, issues := iac.ParseDocuments([]iac.Source{{Name: name, Data: data}})
		if len(issues) > 0 {
			return false
		}
		_, issues = iac.Build(docs, iac.Options{})
		return len(issues) == 0
	}
	return o
}

func defaults() Limits {
	return LimitsFromEnv(func(string) (string, bool) { return "", false })
}

func find(r Report, file string, line int) []Row {
	var out []Row
	for _, x := range r.Rows {
		if x.File == file && x.Line == line {
			out = append(out, x)
		}
	}
	return out
}

func TestImportMicroservices(t *testing.T) {
	res, err := Import("testdata/shop/nginx.conf", options(Options{Limits: defaults(), Apps: map[string]string{"www.example.com": "web"}}))
	if err != nil {
		t.Fatal(err)
	}
	docs := map[string]string{}
	all := res.Report.Markdown()
	for _, f := range res.Files {
		docs[f.Name] = string(f.Data)
		all += string(f.Data)
	}
	for name, wants := range map[string][]string{
		"api.example.com.yaml":    {"app: gateway", "forceHttps: true", "forceHttpsStatus: 301", "set: X-Frame-Options", "value: SAMEORIGIN", "set: X-Env", "remove: X-Powered-By", "path: /orders", "app: orders", "stripPrefix: true"},
		"www.example.com.yaml":    {"app: web", "to: https://example.com", "status: 301"},
		"shop.example.com.yaml":   {"app: orders", "WARNING: access control", "maxBodyBytes: 20971520"},
		"legacy.example.com.yaml": nil,
	} {
		if wants == nil {
			if docs[name] != "" {
				t.Errorf("%s must not be written without an app", name)
			}
			continue
		}
		for _, w := range wants {
			if !strings.Contains(docs[name], w) {
				t.Errorf("%s misses %q:\n%s", name, w, docs[name])
			}
		}
	}
	for _, secret := range []string{"fixture-map-entry", "fixture-header", "htpasswd", "api.pem", "api.key"} {
		if strings.Contains(all, secret) {
			t.Errorf("output leaks %q", secret)
		}
	}
	want := map[string]map[int]string{
		"conf.d/api.conf": {4: StatusMapped, 11: StatusPartial, 12: StatusPartial, 16: StatusUnsupported, 18: StatusMapped, 21: StatusPartial, 22: StatusMapped, 24: StatusUnsupported},
		"conf.d/web.conf": {9: StatusUnsupported, 10: StatusUnsupported, 11: StatusMapped, 12: StatusUnsupported, 16: StatusUnsupported},
		"nginx.conf":      {13: StatusUnsupported, 15: StatusMapped},
	}
	for file, lines := range want {
		for line, status := range lines {
			rows := find(res.Report, file, line)
			if len(rows) == 0 || rows[0].Status != status {
				t.Errorf("%s:%d = %+v, want %s", file, line, rows, status)
			}
		}
	}
	// Nothing is silently dropped: every statement line of every fixture has a row.
	for _, file := range []string{"nginx.conf", "conf.d/api.conf", "conf.d/web.conf", "snippets/proxy.conf", "mime.types"} {
		data, err := os.ReadFile(filepath.Join("testdata/shop", file)) //nolint:gosec // fixed fixture names
		if err != nil {
			t.Fatal(err)
		}
		for i, text := range strings.Split(string(data), "\n") {
			if s := strings.TrimSpace(text); s != "" && s != "}" && len(find(res.Report, file, i+1)) == 0 {
				t.Errorf("%s:%d has no report row", file, i+1)
			}
		}
	}
	t.Log(res.Report.Summary())
}

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestImportWarnsForUnimportedPathProtection(t *testing.T) {
	for _, conf := range []string{
		"server { server_name a.example.com; location / { proxy_pass http://web; } location /admin { auth_basic x; } }",
		"http { allow 10.0.0.0/8; deny all; server { server_name a.example.com; location / { proxy_pass http://web; } } }",
		"server { server_name a.example.com; location / { proxy_pass http://web; } location /x { internal; proxy_pass http://x; } }",
		"server { server_name a.example.com; location / { proxy_pass http://web; } location /x { return 401; } }",
		"server { server_name a.example.com; location / { proxy_pass http://web; } location /x { return 403; } }",
		"server { server_name a.example.com; location / { proxy_pass http://web; } location ~ /\\. { return 404; } }",
		"server { server_name a.example.com; location / { proxy_pass http://web; } location /x { return 444; } }",
	} {
		dir := t.TempDir()
		write(t, dir, "nginx.conf", conf)
		res, err := Import(dir, options(Options{Limits: defaults()}))
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Files) != 1 || !strings.Contains(string(res.Files[0].Data), "WARNING") || len(res.Report.Warnings) == 0 {
			t.Errorf("%s: no access warning: %+v", conf, res.Report.Warnings)
		}
	}
}

func TestImportLocations(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "nginx.conf", `server {
  server_name a.example.com;
  client_max_body_size 1m;
  location / { proxy_pass http://web; client_max_body_size 2m; }
  location /api { proxy_pass http://api; }
  location /api/v2/ { proxy_pass http://apiv2/base/; }
  location = /ping { proxy_pass http://ping; }
  location /inner { internal; proxy_pass http://inner; }
  location /admin { allow 10.0.0.0/8; deny all; proxy_pass http://admin; }
}`)
	res, err := Import(dir, options(Options{Limits: defaults()}))
	if err != nil || len(res.Files) != 1 {
		t.Fatalf("import: %v %+v", err, res)
	}
	doc := string(res.Files[0].Data)
	at := -1
	for _, want := range []string{"maxBodyBytes: 2097152", "path: /ping", "path: /api/v2", "rewritePrefix: /base", "path: /api\n"} {
		i := strings.Index(doc, want)
		if i <= at {
			t.Fatalf("%q missing or out of order:\n%s", want, doc)
		}
		at = i
	}
	if strings.Contains(doc, "/inner") || strings.Contains(doc, "/admin") || !strings.Contains(doc, "WARNING") {
		t.Fatalf("a protected path was opened:\n%s", doc)
	}
}

func TestImportSkipsBodyLimitTheFilesRefuse(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "nginx.conf", "server { server_name a.example.com; client_max_body_size 8k; location / { proxy_pass http://web; } }")
	res, err := Import(dir, options(Options{Limits: defaults()}))
	if err != nil || len(res.Files) != 1 {
		t.Fatalf("the document must still be written: %v %+v", err, res)
	}
	if doc := string(res.Files[0].Data); strings.Contains(doc, "maxBodyBytes") {
		t.Fatalf("limit below the minimum was written:\n%s", doc)
	}
}

func TestImportHostile(t *testing.T) {
	outside := t.TempDir()
	write(t, outside, "stolen.conf", "server { server_name stolen.example.com; location / { proxy_pass http://x; } }")
	cases := []struct {
		name, conf string
		lim        func(*Limits)
		wantErr    string
		wantNote   string
	}{
		{name: "self loop", conf: "include nginx.conf;", wantNote: "loop"},
		{name: "parent escape", conf: "include ../*.conf;", wantNote: "leaves the import root"},
		{name: "absolute escape", conf: "include " + outside + "/stolen.conf;", wantNote: "outside the import root"},
		{name: "prefix escape", conf: "include /etc/nginx/../passwd;", wantNote: "outside the import root"},
		{name: "symlink", conf: "include link.conf;", wantNote: "symlink"},
		{name: "symlinked dir", conf: "include linkdir/stolen.conf;", wantNote: "symlink"},
		{name: "huge", conf: strings.Repeat("a b;\n", 100), lim: func(l *Limits) { l.MaxBytes = 100 }, wantErr: "bytes"},
		{name: "fan out", conf: strings.Repeat("include a.conf;", 10), lim: func(l *Limits) { l.MaxFiles = 5 }, wantErr: "files"},
		{name: "chain", conf: "include b.conf;", lim: func(l *Limits) { l.MaxIncludeDepth = 1 }, wantErr: "nested deeper"},
		{name: "deep blocks", conf: strings.Repeat("a {", 1000), wantErr: "nested too deeply"},
		{name: "unterminated", conf: "server { server_name \"x", wantErr: "unterminated"},
		{name: "interpolation", conf: "server { server_name a.example.com; add_header X-A '${{ env.HOME }}'; location / { proxy_pass http://web; } }", wantNote: "variables"},
		{name: "userinfo", conf: "server { server_name a.example.com; return 301 https://u:hunter2pass@b.example.com; }", wantNote: "without credentials"},
		{name: "lua", conf: "content_by_lua_block { if x then y = {} end }", wantNote: "scripting"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, "nginx.conf", tc.conf)
			write(t, dir, "a.conf", "gzip on;")
			write(t, dir, "b.conf", "include a.conf;")
			if err := os.Symlink(filepath.Join(outside, "stolen.conf"), filepath.Join(dir, "link.conf")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, filepath.Join(dir, "linkdir")); err != nil {
				t.Fatal(err)
			}
			lim := defaults()
			if tc.lim != nil {
				tc.lim(&lim)
			}
			res, err := Import(dir, options(Options{Limits: lim}))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			out := res.Report.Markdown()
			for _, f := range res.Files {
				out += string(f.Data)
			}
			if !strings.Contains(out, tc.wantNote) || strings.Contains(out, "stolen.example.com") || strings.Contains(out, "hunter2pass") || strings.Contains(out, "env.HOME") {
				t.Fatalf("want note %q and no leak:\n%s", tc.wantNote, out)
			}
		})
	}
}
