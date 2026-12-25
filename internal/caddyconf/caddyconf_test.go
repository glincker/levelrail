package caddyconf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/nginxconf"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

func importText(t *testing.T, text string, apps map[string]string, tune func(*nginxconf.Limits)) (*nginxconf.Result, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Caddyfile"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	lim := nginxconf.LimitsFromEnv(func(string) (string, bool) { return "", false })
	if tune != nil {
		tune(&lim)
	}
	return Import(dir, nginxconf.Options{
		Limits: lim, Apps: apps, MaxHeaderRules: trafficpolicy.LimitsFromEnv(func(string) string { return "" }).MaxHeaderRules,
		Valid: func(name string, data []byte) bool {
			docs, issues := iac.ParseDocuments([]iac.Source{{Name: name, Data: data}})
			if len(issues) == 0 {
				_, issues = iac.Build(docs, iac.Options{})
			}
			return len(issues) == 0
		},
	})
}

const shop = `{
	email ops@example.com
}
(common) {
	header {
		-Server
		X-Frame-Options "DENY"
		Authorization "Bearer fixture-header-two"
	}
	encode zstd gzip
}
shop.example.com,
www.example.com {
	import common
	@api path /api/*
	reverse_proxy @api billing:4000
	handle_path /files/* {
		reverse_proxy files:9000
	}
	handle /ping {
		reverse_proxy ping:80
	}
	handle {
		reverse_proxy web:3000 {
			header_up X-Env prod
		}
	}
	request_body {
		max_size 10MB
	}
	tls /etc/ssl/own.pem /etc/ssl/own.key
}
old.example.com {
	redir https://shop.example.com{uri} permanent
}
`

func TestImportSites(t *testing.T) {
	res, err := importText(t, shop, map[string]string{"old.example.com": "web"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	docs, all := map[string]string{}, res.Report.Markdown()
	for _, f := range res.Files {
		docs[f.Name] = string(f.Data)
		all += string(f.Data)
	}
	if len(docs) != 3 {
		t.Fatalf("documents = %v", docs)
	}
	doc, at := docs["www.example.com.yaml"], -1
	for _, want := range []string{"app: web", "remove: Server", "set: X-Frame-Options", "maxBodyBytes: 10000000", "compression: true", "path: /ping", "path: /files", "app: files", "stripPrefix: true", "path: /api"} {
		i := strings.Index(doc, want)
		if i <= at {
			t.Fatalf("%q missing or out of order:\n%s", want, doc)
		}
		at = i
	}
	if old := docs["old.example.com.yaml"]; !strings.Contains(old, "to: https://shop.example.com") || !strings.Contains(old, "status: 301") {
		t.Fatalf("redirect:\n%s", old)
	}
	for _, leak := range []string{"fixture-header", "own.key", "ops@"} {
		if strings.Contains(all, leak) {
			t.Errorf("output leaks %q", leak)
		}
	}
}

func TestImportNeverOpensProtectedPaths(t *testing.T) {
	for name, body := range map[string]string{
		"basic auth":  "handle /admin/* {\n basic_auth {\n  bob x\n }\n reverse_proxy admin:80\n}",
		"site auth":   "forward_auth auth:80 {\n uri /check\n}",
		"address":     "@out not remote_ip 10.0.0.0/8\nrespond @out 403",
		"file import": "import sites/*.caddy",
		"hidden path": "respond /secret/* 404",
	} {
		res, err := importText(t, "a.example.com {\n"+body+"\nreverse_proxy web:80\n}\n", nil, nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(res.Files) != 1 || len(res.Report.Warnings) == 0 {
			t.Fatalf("%s: %+v", name, res.Report)
		}
		if doc := string(res.Files[0].Data); !strings.Contains(doc, "WARNING") || strings.Contains(doc, "admin") {
			t.Errorf("%s:\n%s", name, doc)
		}
	}
}

func TestImportHostile(t *testing.T) {
	for name, tc := range map[string]struct {
		text, wantErr string
		tune          func(*nginxconf.Limits)
	}{
		"empty":        {text: "# nothing", wantErr: "empty"},
		"unterminated": {text: "a.example.com {\n header X \"y\n", wantErr: "unterminated"},
		"unclosed":     {text: "a.example.com {\n", wantErr: "not closed"},
		"deep":         {text: strings.Repeat("a {\n", 1000), wantErr: "nested too deeply"},
		"heredoc":      {text: "a.example.com {\n respond <<X\n X\n}", wantErr: "heredocs"},
		"huge":         {text: strings.Repeat("# x\n", 100), tune: func(l *nginxconf.Limits) { l.MaxBytes = 100 }, wantErr: "larger"},
		"fan out":      {text: "(a) {\n log\n}\nb.example.com {\n" + strings.Repeat("import a\n", 10) + "}", tune: func(l *nginxconf.Limits) { l.MaxFiles = 5 }, wantErr: "imports"},
	} {
		if _, err := importText(t, tc.text, nil, tc.tune); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.wantErr)
		}
	}
	res, err := importText(t, "a.example.com\nreverse_proxy {$HOST}:80\nheader X-A {env.HOME}\n", map[string]string{"a.example.com": "web"}, nil)
	if err != nil || len(res.Files) != 1 {
		t.Fatalf("bare site: %v %+v", err, res)
	}
	if out := string(res.Files[0].Data) + res.Report.Markdown(); strings.Contains(out, "HOME") || strings.Contains(out, "$HOST") {
		t.Fatalf("variables leaked:\n%s", out)
	}
}
