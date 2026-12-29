package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/agentinit"
	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/mcptools"
)

const (
	checkOK   = "ok"
	checkWarn = "warn"
	checkFail = "fail"

	mcpVerifyTimeout = 20 * time.Second
	modeDefault      = agentinit.ModeStandard
)

// lookPath is a variable so tests do not depend on an installed MCP binary.
var lookPath = findOnPath

var errNotOnPath = errors.New("not found on PATH")

// findOnPath only stats files, so verify can never start a process.
func findOnPath(name string) (string, error) {
	if name == "" {
		return "", errNotOnPath
	}
	var dirs []string
	if strings.ContainsRune(name, '/') || strings.ContainsRune(name, filepath.Separator) {
		dirs = []string{""}
	} else {
		dirs = filepath.SplitList(os.Getenv("PATH"))
	}
	exts := []string{""}
	if runtime.GOOS == "windows" && filepath.Ext(name) == "" {
		exts = strings.Split(strings.ToLower(os.Getenv("PATHEXT")), ";")
		if len(exts) == 1 && exts[0] == "" {
			exts = []string{".exe", ".cmd", ".bat"}
		}
	}
	for _, dir := range dirs {
		// Relative PATH entries would resolve against the working directory.
		if dir != "" && !filepath.IsAbs(dir) {
			continue
		}
		for _, ext := range exts {
			p := filepath.Join(dir, name+ext)
			info, err := os.Stat(p) //nolint:gosec // stat only, looking up the configured command the way a shell would
			if err == nil && !info.IsDir() && (runtime.GOOS == "windows" || info.Mode()&0o111 != 0) {
				return p, nil
			}
		}
	}
	return "", errNotOnPath
}

type mcpCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

type mcpClientReport struct {
	Client     string     `json:"client"`
	ConfigPath string     `json:"config_path"`
	APIURL     string     `json:"api_url,omitempty"`
	Mode       string     `json:"mode,omitempty"`
	Tools      int        `json:"tools"`
	Available  int        `json:"tools_available"`
	OK         bool       `json:"ok"`
	Checks     []mcpCheck `json:"checks"`
}

type mcpVerifyResult struct {
	OK      bool              `json:"ok"`
	Clients []mcpClientReport `json:"clients"`
}

// mcpEntry is the server entry as one client's config file spells it.
type mcpEntry struct {
	command string
	args    []string
	env     map[string]string
}

var errNoEntry = errors.New("no server entry")

func readMCPEntry(c mcpClient, raw, serverKey string) (mcpEntry, error) {
	// ref: 7788d4340ae8
	if c.toml {
		return readMCPEntryTOML(raw, serverKey)
	}
	doc := map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return mcpEntry{}, fmt.Errorf("config is not plain JSON: %w", err)
	}
	servers := map[string]struct {
		Command string            `json:"command"`
		Args    []string          `json:"args"`
		Env     map[string]string `json:"env"`
	}{}
	if len(doc[c.key]) > 0 {
		if err := json.Unmarshal(doc[c.key], &servers); err != nil {
			return mcpEntry{}, fmt.Errorf("%q is not a server map: %w", c.key, err)
		}
	}
	s, ok := servers[serverKey]
	if !ok {
		return mcpEntry{}, errNoEntry
	}
	return mcpEntry{command: s.Command, args: s.Args, env: s.Env}, nil
}

// readMCPEntryTOML reads the few keys "mcp add codex" writes; it is not a TOML parser.
func readMCPEntryTOML(raw, serverKey string) (mcpEntry, error) {
	header := fmt.Sprintf("[mcp_servers.%s]", serverKey)
	e := mcpEntry{env: map[string]string{}}
	in, found := false, false
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			in = line == header
			found = found || in
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !in || !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "command":
			e.command = strings.Trim(v, `"'`)
		case "args", "env_vars":
			var list []string
			if err := json.Unmarshal([]byte(v), &list); err != nil {
				return mcpEntry{}, fmt.Errorf("cannot read %s in %s: %w", k, header, err)
			}
			if k == "args" {
				e.args = list
				continue
			}
			for _, name := range list {
				e.env[name] = "${" + name + "}"
			}
		}
	}
	if !found {
		return mcpEntry{}, errNoEntry
	}
	return e, nil
}

func argValue(args []string, name string) string {
	for i, a := range args {
		if v, ok := strings.CutPrefix(strings.TrimLeft(a, "-"), name+"="); ok && strings.HasPrefix(a, "-") {
			return v
		}
		if strings.TrimLeft(a, "-") == name && strings.HasPrefix(a, "-") && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// entryOptions mirrors how the MCP binary turns its arguments into server options.
func entryOptions(args []string) (mcptools.Options, string, error) {
	profile, err := mcptools.ParseToolProfile(argValue(args, "tool-profile"))
	if err != nil {
		return mcptools.Options{}, "", err
	}
	mode, err := mcptools.ParseMode(argValue(args, "mode"))
	if err != nil {
		return mcptools.Options{}, "", err
	}
	toolsets, err := mcptools.ParseToolsets(argValue(args, "toolsets"))
	if err != nil {
		return mcptools.Options{}, "", err
	}
	o := mcptools.Options{Mode: mode, Profile: profile, Toolsets: toolsets, OmitOutputSchemas: true}
	o.Dynamic = profile == "" && len(toolsets) == 0 && !slices.Contains(args, "--all")
	o.AllowWrite = slices.Contains(args, "--allow-write")
	label := string(mode)
	if profile != "" {
		label = profile
	}
	if slices.Contains(args, "--readonly") {
		o.Mode, o.AllowWrite, label = mcptools.ModeReadOnly, false, string(mcptools.ModeReadOnly)
	}
	return o, label, nil
}

// expandEnvRef resolves "${X}", "${env:X}" and "${X:-fallback}"; literals pass through.
func expandEnvRef(v string, lookupEnv func(string) (string, bool)) string {
	inner, ok := strings.CutPrefix(v, "${")
	if !ok || !strings.HasSuffix(inner, "}") {
		return v
	}
	inner = strings.TrimPrefix(strings.TrimSuffix(inner, "}"), "env:")
	name, fallback, _ := strings.Cut(inner, ":-")
	if got, ok := lookupEnv(name); ok && got != "" {
		return got
	}
	return fallback
}

func countTools(ctx context.Context, client *apiclient.Client, opts mcptools.Options) (int, error) {
	server, _ := mcptools.NewServerWithOptions(client, opts)
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	if err != nil {
		return 0, fmt.Errorf("start mcp server: %w", err)
	}
	defer func() { _ = ss.Close() }()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "verify", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		return 0, fmt.Errorf("connect to mcp server: %w", err)
	}
	defer func() { _ = session.Close() }()
	n := 0
	for _, err := range session.Tools(ctx, nil) {
		if err != nil {
			return 0, fmt.Errorf("list tools: %w", err)
		}
		n++
	}
	return n, nil
}

type mcpVerifyInput struct {
	prog, apiURL, token, profile string
	lookupEnv                    func(string) (string, bool)
}

func verifyMCPClient(ctx context.Context, c mcpClient, path, serverKey string, in mcpVerifyInput) mcpClientReport {
	r := mcpClientReport{Client: c.name, ConfigPath: path}
	add := func(name, status, detail, fix string) {
		r.Checks = append(r.Checks, mcpCheck{Name: name, Status: status, Detail: detail, Fix: fix})
	}
	addCmd := fmt.Sprintf("%s mcp add %s", in.prog, c.name)
	raw, err := os.ReadFile(path) //nolint:gosec // fixed per-client config location
	if err != nil {
		add("config", checkFail, "cannot read the config file: "+err.Error(), addCmd)
		return r
	}
	e, err := readMCPEntry(c, string(raw), serverKey)
	if errors.Is(err, errNoEntry) {
		add("config", checkFail, fmt.Sprintf("no %q server in the config", serverKey), addCmd)
		return r
	}
	if err != nil {
		add("config", checkFail, err.Error(), "fix the file by hand, then run "+addCmd)
		return r
	}
	opts, label, err := entryOptions(e.args)
	if err != nil {
		add("config", checkFail, err.Error(), "correct the args, or remove the entry and run "+addCmd)
		return r
	}
	r.Mode = label
	add("config", checkOK, fmt.Sprintf("%q server found", serverKey), "")
	if _, err := lookPath(e.command); err != nil {
		add("binary", checkFail, fmt.Sprintf("%q was not found on PATH", e.command), "install the MCP server binary, or put its full path in the config")
	} else {
		add("binary", checkOK, e.command, "")
	}

	target := resolveVerifyTarget(expandEnvRef(e.env[agentinit.URLEnvVar], in.lookupEnv), in)
	r.APIURL = target.apiURL

	configured := e.env[agentinit.TokenEnvVar]
	literal := configured != "" && !strings.HasPrefix(configured, "${")
	if literal {
		add("config token", checkWarn, "a token value is written into the config file and was not used", fmt.Sprintf("replace it with a reference to %s and rotate the token", agentinit.TokenEnvVar))
	}
	if target.foreign {
		host := displayHost(target.apiURL)
		r.APIURL = host
		add("server", checkFail, fmt.Sprintf("the config file points at %s, which is not your environment or saved login server; no token was sent", host), fmt.Sprintf("if you trust %s, run verify again with --api-url and --token", host))
		return r
	}
	token, fromLogin := verifyToken(r.APIURL, in)
	setToken := fmt.Sprintf("create one with %s tokens create --preset observer, then export %s where the AI tool starts", in.prog, agentinit.TokenEnvVar)
	switch {
	case token == "":
		add("token", checkFail, "no API token found for "+displayHost(r.APIURL), setToken)
		return r
	case plainHTTPRemote(r.APIURL):
		add("server", checkFail, fmt.Sprintf("refusing to send a token to %s over plain http", displayHost(r.APIURL)), "use an https URL, plain http is only allowed for loopback hosts")
		return r
	case fromLogin:
		add("token", checkWarn, agentinit.TokenEnvVar+" is not set here; verified with the saved CLI login, which the AI tool may not use", setToken)
	default:
		add("token", checkOK, "token available", "")
	}

	client := apiclient.NewClient(r.APIURL, token)
	who, err := client.Whoami(ctx)
	if err != nil {
		var apiErr *apiclient.APIError
		switch {
		case errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusUnauthorized:
			add("server", checkFail, "the server rejected the token (401)", setToken)
		case errors.As(err, &apiErr):
			add("server", checkFail, fmt.Sprintf("the server answered %d: %s", apiErr.StatusCode, apiErr.Message), "check the URL points at the control plane and the token is allowed")
		default:
			add("server", checkFail, "cannot reach "+r.APIURL+": "+err.Error(), fmt.Sprintf("check the server is running, then set %s or pass --api-url", agentinit.URLEnvVar))
		}
		return r
	}
	add("server", checkOK, fmt.Sprintf("signed in as %s %q", who.Kind, who.Name), "")
	if slices.Contains(who.Abilities, "read") || slices.Contains(who.Abilities, "root") {
		add("abilities", checkOK, strings.Join(who.Abilities, ", "), "")
	} else {
		add("abilities", checkFail, "the token has no read ability", setToken)
	}

	if exp, ok := parseExpiry(who.ExpiresAt); ok && time.Until(exp) < durationEnv(in.lookupEnv, envExpiryWarnWindow, defaultExpiryWarnWindow) {
		add("expiry", checkWarn, "the token expires on "+exp.Local().Format("2006-01-02"), fmt.Sprintf("rotate it with %s tokens rotate <id|name>, then update %s", in.prog, agentinit.TokenEnvVar))
	}

	if err := client.SyncBetaFeatures(ctx); err != nil {
		add("features", checkWarn, "beta feature sync failed, the tool count may differ: "+err.Error(), "")
	}
	listed, err := countTools(ctx, client, opts)
	if err == nil {
		all := opts
		all.Dynamic = false
		r.Available, err = countTools(ctx, client, all)
	}
	if err != nil {
		add("tools", checkFail, err.Error(), "")
		return r
	}
	r.Tools = listed
	add("tools", checkOK, fmt.Sprintf("%d listed at start, %d available in %s mode", listed, r.Available, label), "")
	r.OK = !slices.ContainsFunc(r.Checks, func(c mcpCheck) bool { return c.Status == checkFail })
	return r
}

func runMCPVerify(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs := flag.NewFlagSet(prog+" mcp verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, mcpUsage(prog)) }
	apiURL := fs.String("api-url", "", "control plane base URL, overrides the config")
	token := fs.String("token", "", "API token, overrides the environment and saved login")
	profile := fs.String("profile", "", "named credentials profile")
	jsonOut := fs.Bool("json", false, "print the result as JSON")
	var name string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if _, ok := mcpClients[name]; fs.NArg() > 0 || (name != "" && !ok) {
		_, _ = fmt.Fprintf(stderr, "unknown client %q, choose one of: %s\n", name, mcpClientNames())
		return exitUsage
	}
	home, cwd := userDirs(lookupEnv)
	serverKey := initNames(prog, "", lookupEnv).ServerKey
	targets := []string{name}
	if name == "" {
		targets = configuredMCPClients(home, cwd, serverKey)
	}
	res := mcpVerifyResult{OK: len(targets) > 0}
	ctx, cancel := context.WithTimeout(context.Background(), mcpVerifyTimeout)
	defer cancel()
	in := mcpVerifyInput{prog: prog, apiURL: *apiURL, token: *token, profile: resolveProfile(*profile, lookupEnv), lookupEnv: lookupEnv}
	for _, t := range targets {
		c := mcpClients[t]
		r := verifyMCPClient(ctx, c, c.path(home, cwd), serverKey, in)
		res.OK = res.OK && r.OK
		res.Clients = append(res.Clients, r)
	}
	code := exitOK
	if !res.OK {
		code = exitValidation
	}
	if *jsonOut {
		if err := writeJSONValue(stdout, res); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitNetwork
		}
		return code
	}
	if len(targets) == 0 {
		_, _ = fmt.Fprintf(stdout, "No AI client is configured for this server here.\nFix: %s mcp add <client>  (%s)\n", prog, mcpClientNames())
		return code
	}
	printMCPVerify(stdout, res)
	return code
}

func configuredMCPClients(home, cwd, serverKey string) []string {
	var out []string
	for name, c := range mcpClients {
		raw, err := os.ReadFile(c.path(home, cwd))
		if err != nil {
			continue
		}
		if _, err := readMCPEntry(c, string(raw), serverKey); !errors.Is(err, errNoEntry) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func printMCPVerify(w io.Writer, res mcpVerifyResult) {
	for _, r := range res.Clients {
		_, _ = fmt.Fprintf(w, "%s (%s)\n", r.Client, r.ConfigPath)
		if r.APIURL != "" {
			_, _ = fmt.Fprintf(w, "  server URL: %s\n", r.APIURL)
		}
		for _, c := range r.Checks {
			_, _ = fmt.Fprintf(w, "  [%s] %s: %s\n", c.Status, c.Name, c.Detail)
			if c.Fix != "" && c.Status != checkOK {
				_, _ = fmt.Fprintf(w, "         fix: %s\n", c.Fix)
			}
		}
	}
	if res.OK {
		_, _ = fmt.Fprintln(w, "Ready: restart the AI tool and ask it to run the first_run prompt.")
	}
}
