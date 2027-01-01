package proxyrepo

import (
	"context"
	"strings"
	"testing"
)

func TestUncheckableDirectivesAreNotAPass(t *testing.T) {
	cfg := testConfig
	cfg.Images = map[Engine]string{EngineNginx: "nginx:test", EngineHAProxy: "haproxy:test"}
	cases := map[string]struct {
		engine Engine
		body   string
		line   int // 0 means the check runs
	}{
		"haproxy script":              {EngineHAProxy, "global\n  lua-load /tmp/repo/a.txt\n", 2},
		"haproxy script per thread":   {EngineHAProxy, "global\n\tlua-load-per-thread a.txt\n", 2},
		"haproxy script path":         {EngineHAProxy, "global\n  lua-prepend-path a\n", 2},
		"haproxy quoted keyword":      {EngineHAProxy, "global\n  \"lua\"-load a.txt\n", 2},
		"haproxy escaped keyword":     {EngineHAProxy, "global\n  lua\\-load a.txt\n", 2},
		"haproxy keyword by variable": {EngineHAProxy, "global\n  \"${X}\" a.txt\n", 2},
		"haproxy comment":             {EngineHAProxy, "global\n  # lua-load a.txt\n", 0},
		"haproxy variable argument":   {EngineHAProxy, "global\n  node \"$NAME\"\n", 0},
		"module":                      {EngineNginx, "events {}\nload_module /tmp/repo/a.so;\n", 2},
		"js":                          {EngineNginx, "js_import a.js;\n", 1},
		"perl":                        {EngineNginx, "server {\n  perl_require a.pm;\n}\n", 2},
		"perl handler":                {EngineNginx, "location / { perl 'sub {}'; }\n", 1},
		"lua block":                   {EngineNginx, "init_by_lua_block {\n}\n", 1},
		"quoted name":                 {EngineNginx, "events {}\"load_module\" a.so;\n", 1},
		"name after a close":          {EngineNginx, "events {}load_module a.so;\n", 1},
		"escaped name":                {EngineNginx, "in\\clude a;\n\"js_import\"\na.js;\n", 2},
		"absolute include":            {EngineNginx, "include /etc/nginx/conf.d/*.conf;\n", 1},
		"quoted absolute include":     {EngineNginx, "server{include\n\"/etc/hosts\";}\n", 1},
		"include above the folder":    {EngineNginx, "include a/../../x;\n", 1},
		"include by dot pattern":      {EngineNginx, "include /tmp/repo/.*/x;\n", 1},
		"absolute include climbing":   {EngineNginx, "include /tmp/repo/../lr/x;\n", 1},
		"image files":                 {EngineNginx, "include /etc/nginx/mime.types;\ninclude /etc/nginx/fastcgi_params;\n", 0},
		"inside the folder":           {EngineNginx, "include /tmp/repo/a.conf;\ninclude conf.d/*.conf;\n", 0},
		"comment and text":            {EngineNginx, "# load_module a;\nreturn 200 'js_import a; include /etc/x;';\n", 0},
	}
	for name, tc := range cases {
		rt := &fakeRuntime{output: "lr-exit=0\n"}
		file := map[Engine]string{EngineNginx: "site.conf", EngineHAProxy: "haproxy.cfg"}[tc.engine]
		res := Check(context.Background(), rt, cfg, tc.engine, []File{{Name: file, Body: []byte(tc.body)}})
		if tc.line == 0 {
			if res.Verdict != VerdictPassed {
				t.Errorf("%s: verdict = %s %+v, want passed", name, res.Verdict, res.Findings)
			}
			continue
		}
		var last Finding
		if n := len(res.Findings); n > 0 {
			last = res.Findings[n-1]
		}
		if res.Verdict != VerdictCouldNotCheck || last.File != file || last.Line != tc.line || len(rt.calls) != 0 {
			t.Errorf("%s: verdict %s findings %+v after %d container calls, want could_not_check on line %d", name, res.Verdict, res.Findings, len(rt.calls), tc.line)
		}
	}
}

func FuzzNginxDirectives(f *testing.F) {
	f.Add([]byte("http { include \"a\\\" b\"; }\n# c\n${x}{"))
	f.Fuzz(func(t *testing.T, body []byte) {
		lines := strings.Count(string(body), "\n") + 1
		eachNginxDirective(body, func(words []string, line int) {
			if len(words) == 0 || line < 1 || line > lines {
				t.Fatalf("words %q on line %d of %d", words, line, lines)
			}
		})
	})
}
