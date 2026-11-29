package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintDeployWhyStripsTerminalEscapes(t *testing.T) {
	var out bytes.Buffer
	printDeployWhy(&out, apiclient.DeployWhy{
		DeployID: "d1", Verdict: "new_logs", NewTemplateCount: 1,
		NewTemplates: []apiclient.DeployWhyTemplate{{Count: 2, Sample: "\x1b[31mpanic\x1b[0m\x07 \x1b]0;title\x07bad\rline"}},
	})
	got := out.String()
	if strings.ContainsAny(got, "\x1b\x07\r") {
		t.Fatalf("control characters leaked: %q", got)
	}
	if !strings.Contains(got, "2x panic badline") {
		t.Fatalf("sample text lost: %q", got)
	}
}

func TestPrintDeployWhyEnvTable(t *testing.T) {
	cases := []struct {
		name    string
		in      apiclient.DeployWhy
		want    []string
		notWant []string
	}{
		{"absent", apiclient.DeployWhy{DeployID: "d", Verdict: "ok"}, nil, []string{"env ", "contract"}},
		{"env_by", apiclient.DeployWhy{DeployID: "d", Verdict: "x", Summary: []string{"s"}, Changes: &apiclient.DeployWhyChanges{EnvBy: []apiclient.DeployWhyEnvBy{{Key: "DB_URL", Action: "set", Actor: "ana", Source: "cli", At: "2026-11-29T10:00:00Z"}}}},
			[]string{"env DB_URL: set by ana via cli at 2026-11-29T10:00:00Z"}, nil},
		{"hints", apiclient.DeployWhy{DeployID: "d", Verdict: "x", EnvHints: []apiclient.DeployWhyEnvHint{{Key: "PORT", Kind: "required", Reason: "missing"}}},
			[]string{"contract PORT (required): missing"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			printDeployWhy(&out, tc.in)
			for _, w := range tc.want {
				if !strings.Contains(out.String(), w) {
					t.Errorf("missing %q in %q", w, out.String())
				}
			}
			for _, w := range tc.notWant {
				if strings.Contains(out.String(), w) {
					t.Errorf("unexpected %q in %q", w, out.String())
				}
			}
		})
	}
}

func TestDeploymentsWhyRoundTripEnvFields(t *testing.T) {
	body := `{"deploy_id":"d1","verdict":"crash","new_template_count":0,"new_templates":[],"summary":["boom"],"changes":{"env_by":[{"key":"A","action":"set","actor":"ana","source":"api","at":"t1"}]},"env_hints":[{"key":"B","kind":"required","reason":"missing"}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	for _, asJSON := range []bool{false, true} {
		args := []string{"d1", "--api-url", srv.URL}
		if asJSON {
			args = append(args, "--json")
		}
		var out, errBuf bytes.Buffer
		if code := runDeploymentsWhy("levelrail-cli-test", args, &out, &errBuf, envMap()); code != exitOK {
			t.Fatalf("exit = %d, stderr = %q", code, errBuf.String())
		}
		for _, want := range []string{"A", "B"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("json=%t missing %q: %s", asJSON, want, out.String())
			}
		}
		if asJSON && (!strings.Contains(out.String(), `"env_by"`) || !strings.Contains(out.String(), `"env_hints"`)) {
			t.Errorf("json keys lost: %s", out.String())
		}
	}
}
