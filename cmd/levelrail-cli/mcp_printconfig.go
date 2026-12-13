package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/agentinit"
)

// printConfigClients are the clients print-config renders; the dashboard card mirrors this list.
var printConfigClients = []string{"claude-code", "cursor", "vscode", "codex"}

// printConfigURLPlaceholder stands in for the control plane URL when none is configured.
const printConfigURLPlaceholder = "https://levelrail.example.com"

// mcpSnippet is one ready to paste config block.
type mcpSnippet struct {
	Transport string `json:"transport"`
	File      string `json:"file"`
	Language  string `json:"language"`
	Content   string `json:"content"`
}

// mcpPrintConfigResult is the --json output; it carries only env references, never a token.
type mcpPrintConfigResult struct {
	Client   string       `json:"client"`
	Mode     string       `json:"mode"`
	APIURL   string       `json:"api_url"`
	Snippets []mcpSnippet `json:"snippets"`
}

var printConfigFiles = map[string]string{
	"claude-code": ".mcp.json",
	"cursor":      ".cursor/mcp.json",
	"vscode":      ".vscode/mcp.json",
	"codex":       "~/.codex/config.toml",
}

func isPrintConfigClient(name string) bool {
	// ref: 1c151644eebd
	for _, c := range printConfigClients {
		if c == name {
			return true
		}
	}
	return false
}

// remoteMCPJSON renders the streamable HTTP entry; the bearer token is an env reference.
func remoteMCPJSON(client string, o agentinit.Options, url string) (string, error) {
	c := mcpClients[client]
	header := "Bearer " + fmt.Sprintf(c.envRef, agentinit.TokenEnvVar)
	entry := map[string]any{"url": url, "headers": map[string]string{"Authorization": header}}
	if client == "claude-code" || client == "vscode" {
		entry["type"] = "http"
	}
	raw, err := json.MarshalIndent(map[string]any{c.key: map[string]any{o.ServerKey: entry}}, "", "  ")
	if err != nil {
		return "", err
	}
	return string(raw) + "\n", nil
}

// remoteMCPTOML renders the Codex streamable HTTP table; the token is read from the named variable.
func remoteMCPTOML(o agentinit.Options, url string) string {
	return fmt.Sprintf("[mcp_servers.%s]\nurl = %q\nbearer_token_env_var = %q\n", o.ServerKey, url, agentinit.TokenEnvVar)
}

func buildPrintConfig(client, transport string, o agentinit.Options) (mcpPrintConfigResult, error) {
	res := mcpPrintConfigResult{Client: client, Mode: o.Mode, APIURL: o.APIURL}
	lang := "json"
	if client == "codex" {
		lang = "toml"
	}
	remoteURL := strings.TrimRight(o.APIURL, "/") + "/mcp"
	if transport == "stdio" || transport == "both" {
		var body string
		var err error
		if client == "codex" {
			body, err = mcpEntryTOML("", o)
		} else {
			body, err = mcpEntryJSON(mcpClients[client], "", o)
		}
		if err != nil {
			return res, err
		}
		res.Snippets = append(res.Snippets, mcpSnippet{Transport: "stdio", File: printConfigFiles[client], Language: lang, Content: body})
	}
	if transport == "http" || transport == "both" {
		body := remoteMCPTOML(o, remoteURL)
		if client != "codex" {
			var err error
			if body, err = remoteMCPJSON(client, o, remoteURL); err != nil {
				return res, err
			}
		}
		res.Snippets = append(res.Snippets, mcpSnippet{Transport: "http", File: printConfigFiles[client], Language: lang, Content: body})
	}
	return res, nil
}

func runMCPPrintConfig(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs := flag.NewFlagSet(prog+" mcp print-config", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, mcpUsage(prog)) }
	mode := fs.String("mode", agentinit.ModeAgentCore, "MCP tool exposure: agent-core, read-only, standard or full")
	transport := fs.String("transport", "both", "stdio, http or both")
	apiURL := fs.String("api-url", "", "control plane URL for the remote snippet (default: APP_API_URL, then a placeholder)")
	jsonOut := fs.Bool("json", false, "print the snippets as JSON")
	rest := args
	var name string
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		name, rest = rest[0], rest[1:]
	}
	if err := fs.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	fail := func(msg string) int {
		if *jsonOut {
			_ = writeJSONValue(stdout, jsonError{Error: msg, Code: errCodeValidation, ExitCode: exitUsage})
			return exitUsage
		}
		_, _ = fmt.Fprintln(stderr, msg)
		return exitUsage
	}
	if !isPrintConfigClient(name) || fs.NArg() > 0 {
		return fail(fmt.Sprintf("unknown or missing client %q, choose one of: %s", name, strings.Join(printConfigClients, ", ")))
	}
	if !agentinit.ValidMode(*mode) {
		return fail(fmt.Sprintf("--mode must be agent-core, read-only, standard or full, got %q", *mode))
	}
	if *transport != "stdio" && *transport != "http" && *transport != "both" {
		return fail(fmt.Sprintf("--transport must be stdio, http or both, got %q", *transport))
	}
	o := agentinit.Options{Names: initNames(prog, "", lookupEnv), Mode: *mode, APIURL: *apiURL}
	if o.APIURL == "" {
		o.APIURL, _ = lookupEnv(agentinit.URLEnvVar)
	}
	if o.APIURL == "" {
		o.APIURL = printConfigURLPlaceholder
	}
	res, err := buildPrintConfig(name, *transport, o)
	if err != nil {
		return fail(err.Error())
	}
	if *jsonOut {
		return mcpWriteJSON(stdout, stderr, res)
	}
	for i, s := range res.Snippets {
		if i > 0 {
			_, _ = fmt.Fprintln(stdout)
		}
		_, _ = fmt.Fprintf(stdout, "# %s (%s), set %s in the environment your client starts from\n%s", s.File, s.Transport, agentinit.TokenEnvVar, s.Content)
	}
	return exitOK
}
