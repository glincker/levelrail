package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func printConfigEnv(k string) (string, bool) {
	if k == "APP_API_TOKEN" {
		return "canary-token-value", true
	}
	return "", false
}

func runPrintConfig(t *testing.T, args ...string) (string, int) {
	t.Helper()
	var out, errb bytes.Buffer
	code := runMCP("levelrail-cli", append([]string{"print-config"}, args...), &out, &errb, printConfigEnv)
	return out.String() + errb.String(), code
}

func TestMCPPrintConfigGolden(t *testing.T) {
	cases := []struct {
		client, transport, want string
	}{
		{"claude-code", "http", "{\n  \"mcpServers\": {\n    \"levelrail\": {\n      \"headers\": {\n        \"Authorization\": \"Bearer ${APP_API_TOKEN}\"\n      },\n      \"type\": \"http\",\n      \"url\": \"https://lr.example.org/mcp\"\n    }\n  }\n}\n"},
		{"cursor", "http", "{\n  \"mcpServers\": {\n    \"levelrail\": {\n      \"headers\": {\n        \"Authorization\": \"Bearer ${env:APP_API_TOKEN}\"\n      },\n      \"url\": \"https://lr.example.org/mcp\"\n    }\n  }\n}\n"},
		{"vscode", "http", "{\n  \"servers\": {\n    \"levelrail\": {\n      \"headers\": {\n        \"Authorization\": \"Bearer ${env:APP_API_TOKEN}\"\n      },\n      \"type\": \"http\",\n      \"url\": \"https://lr.example.org/mcp\"\n    }\n  }\n}\n"},
		{"codex", "http", "[mcp_servers.levelrail]\nurl = \"https://lr.example.org/mcp\"\nbearer_token_env_var = \"APP_API_TOKEN\"\n"},
		{"codex", "stdio", "[mcp_servers.levelrail]\ncommand = \"levelrail-mcp\"\nargs = [\"--tool-profile\", \"agent-core\"]\nenv_vars = [\"APP_API_TOKEN\"]\n"},
	}
	for _, c := range cases {
		t.Run(c.client+"/"+c.transport, func(t *testing.T) {
			out, code := runPrintConfig(t, c.client, "--transport", c.transport, "--api-url", "https://lr.example.org/")
			if code != exitOK {
				t.Fatalf("exit %d: %s", code, out)
			}
			if !strings.Contains(out, c.want) {
				t.Fatalf("snippet drifted\nwant:\n%s\ngot:\n%s", c.want, out)
			}
		})
	}
}

func TestMCPPrintConfigJSONNeverCarriesToken(t *testing.T) {
	for _, client := range printConfigClients {
		out, code := runPrintConfig(t, client, "--json", "--mode", "read-only")
		if code != exitOK {
			t.Fatalf("%s exit %d: %s", client, code, out)
		}
		if strings.Contains(out, "canary-token-value") {
			t.Fatalf("%s leaked the token: %s", client, out)
		}
		var res mcpPrintConfigResult
		if err := json.Unmarshal([]byte(out), &res); err != nil {
			t.Fatalf("%s not json: %v", client, err)
		}
		if res.Client != client || len(res.Snippets) != 2 || res.Snippets[0].Transport != "stdio" || res.Snippets[1].Transport != "http" {
			t.Fatalf("%s result %+v", client, res)
		}
		if !strings.Contains(res.Snippets[0].Content, "read-only") || !strings.Contains(res.Snippets[1].Content, "https://levelrail.example.com/mcp") {
			t.Fatalf("%s snippets %+v", client, res.Snippets)
		}
	}
}

func TestMCPPrintConfigRejectsBadInput(t *testing.T) {
	for _, args := range [][]string{{}, {"zed"}, {"cursor", "--mode", "bogus"}, {"cursor", "--transport", "sse"}} {
		if out, code := runPrintConfig(t, args...); code != exitUsage {
			t.Fatalf("%v: exit %d %s", args, code, out)
		}
	}
}
