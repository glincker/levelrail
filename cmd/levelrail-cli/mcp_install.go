package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/agentinit"
	"golang.org/x/term"
)

// mcpInstallTokenEnvDefault is the variable name the printed snippets reference, never its value.
const mcpInstallTokenEnvDefault = "LEVELRAIL_MCP_TOKEN" //nolint:gosec // env var name, not a credential

// mcpInstallGOOS is a variable so tests can render the Windows and Linux path tables.
var mcpInstallGOOS = runtime.GOOS

var mcpInstallClientNames = []string{"claude-desktop", "cursor", "vscode", "claude-code"}

var envNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// mcpInstallResult is the --json output; it holds env variable names and placeholders only.
type mcpInstallResult struct {
	Client      string   `json:"client"`
	ConfigPath  string   `json:"config_path,omitempty"`
	URL         string   `json:"url"`
	TokenEnv    string   `json:"token_env"`
	Snippet     string   `json:"snippet"`
	Command     string   `json:"command,omitempty"`
	Notes       []string `json:"notes"`
	Written     bool     `json:"written"`
	Changed     bool     `json:"changed"`
	BackupPath  string   `json:"backup_path,omitempty"`
	DiffSummary string   `json:"diff_summary,omitempty"`
}

// mcpInstallPath returns the user level config file for a client on the given OS.
func mcpInstallPath(goos, client, home string, lookupEnv func(string) (string, bool)) string {
	// ref: 0d68f17f16a8
	appData := filepath.Join(home, "AppData", "Roaming")
	if v, ok := lookupEnv("APPDATA"); ok && v != "" {
		appData = v
	}
	support := func(app string) string {
		switch goos {
		case "darwin":
			return filepath.Join(home, "Library", "Application Support", app)
		case "windows":
			return filepath.Join(appData, app)
		}
		return filepath.Join(home, ".config", app)
	}
	switch client {
	case "claude-desktop":
		return filepath.Join(support("Claude"), "claude_desktop_config.json")
	case "cursor":
		return filepath.Join(home, ".cursor", "mcp.json")
	case "vscode":
		return filepath.Join(support("Code"), "User", "mcp.json")
	}
	return ""
}

// mcpInstallEntry builds the server entry and the JSON key that holds servers for a client.
func mcpInstallEntry(client, url, tokenEnv string) (key string, entry map[string]any, notes []string) {
	switch client {
	case "claude-desktop":
		// Claude Desktop does not expand env references in its config, so the bridge reads the header
		// from its own env block and the value is a placeholder to fill in by hand.
		return "mcpServers", map[string]any{
			"command": "npx",
			"args":    []string{"-y", "mcp-remote", url, "--header", "Authorization:${" + tokenEnv + "}"},
			"env":     map[string]string{tokenEnv: "Bearer REPLACE_WITH_YOUR_TOKEN"},
		}, []string{
			"Claude Desktop does not expand environment variables in this file. Replace REPLACE_WITH_YOUR_TOKEN with your agent token by hand, keep the word Bearer and the space.",
			"This uses the mcp-remote bridge through npx, so Node.js must be installed. Restart Claude Desktop after editing.",
		}
	case "cursor":
		return "mcpServers", map[string]any{
			"url":     url,
			"headers": map[string]string{"Authorization": "Bearer ${env:" + tokenEnv + "}"},
		}, []string{"Export " + tokenEnv + " in the environment Cursor starts from, then restart Cursor."}
	case "vscode":
		return "servers", map[string]any{
			"type":    "http",
			"url":     url,
			"headers": map[string]string{"Authorization": "Bearer ${env:" + tokenEnv + "}"},
		}, []string{"Export " + tokenEnv + " in the environment VS Code starts from, then reload the window."}
	}
	return "", nil, nil
}

// mcpShellQuote single quotes a value so the shell passes ${VAR} through untouched.
func mcpShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// kvPair keeps JSON key order so a merge leaves unrelated entries as they were.
type kvPair struct {
	key string
	val json.RawMessage
}

func parseOrdered(data []byte) ([]kvPair, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errors.New("expected a JSON object")
	}
	var out []kvPair
	seen := map[string]bool{}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k, _ := kt.(string)
		if seen[k] {
			return nil, fmt.Errorf("duplicate key %q", k)
		}
		seen[k] = true
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		out = append(out, kvPair{k, raw})
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected data after the JSON object")
	}
	return out, nil
}

func encodeOrdered(kvs []kvPair) []byte {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, p := range kvs {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(p.key)
		b.Write(k)
		b.WriteByte(':')
		b.Write(p.val)
	}
	b.WriteByte('}')
	return b.Bytes()
}

func setOrdered(kvs []kvPair, key string, val json.RawMessage) []kvPair {
	for i := range kvs {
		if kvs[i].key == key {
			kvs[i].val = val
			return kvs
		}
	}
	return append(kvs, kvPair{key, val})
}

func hasOrdered(kvs []kvPair, key string) (json.RawMessage, bool) {
	for _, p := range kvs {
		if p.key == key {
			return p.val, true
		}
	}
	return nil, false
}

// mcpInstallMerge adds one server entry to existing config text. It refuses anything it cannot parse
// as plain JSON and never replaces an entry of the same name unless force is set.
func mcpInstallMerge(existing, key, name string, entry map[string]any, force bool) (string, error) {
	var top []kvPair
	if strings.TrimSpace(existing) != "" {
		var err error
		if top, err = parseOrdered([]byte(existing)); err != nil {
			return "", fmt.Errorf("the config file is not plain JSON (comments are not supported), edit it by hand or use the snippet: %w", err)
		}
	}
	var servers []kvPair
	if raw, ok := hasOrdered(top, key); ok {
		var err error
		if servers, err = parseOrdered(raw); err != nil {
			return "", fmt.Errorf("%q in the config file is not an object: %w", key, err)
		}
	}
	if _, exists := hasOrdered(servers, name); exists && !force {
		return "", fmt.Errorf("a server named %q already exists in the config file, pass --force to replace it or --name to pick another name", name)
	}
	ev, err := json.Marshal(entry)
	if err != nil {
		return "", err
	}
	servers = setOrdered(servers, name, ev)
	top = setOrdered(top, key, encodeOrdered(servers))
	var out bytes.Buffer
	if err := json.Indent(&out, encodeOrdered(top), "", "  "); err != nil {
		return "", err
	}
	out.WriteByte('\n')
	return out.String(), nil
}

// mcpInstallResolve resolves symlinks on the deepest existing part of path and refuses a result that
// leaves every allowed root. It returns the real path to write.
func mcpInstallResolve(path string, roots []string) (string, error) {
	rest := ""
	cur := filepath.Clean(path)
	for {
		if _, err := os.Lstat(cur); err == nil {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", fmt.Errorf("no existing parent directory for %s", path)
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
	resolved, err := filepath.EvalSymlinks(cur)
	if err != nil {
		return "", err
	}
	resolved = filepath.Join(resolved, rest)
	for _, r := range roots {
		rr, err := filepath.EvalSymlinks(r)
		if err != nil {
			continue
		}
		if resolved == rr || strings.HasPrefix(resolved, rr+string(filepath.Separator)) {
			return resolved, nil
		}
	}
	return "", fmt.Errorf("refusing to write %s: it resolves to %s, outside your home directory", path, resolved)
}

func mcpInstallBackup(path string, data []byte) (string, error) {
	bak := fmt.Sprintf("%s.bak-%s", path, time.Now().UTC().Format("20060102T150405Z"))
	f, err := os.OpenFile(bak, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // sibling of a resolved config path
	if err != nil {
		return "", err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return "", err
	}
	return bak, f.Close()
}

// mcpInstallAtomicWrite writes through a temp file in the same directory and renames it into place.
func mcpInstallAtomicWrite(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".levelrail-mcp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(name)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	ok = true
	return nil
}

func runMCPInstall(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs := flag.NewFlagSet(prog+" mcp install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, mcpUsage(prog)) }
	urlFlag := fs.String("url", "", "control plane URL (default: the configured server)")
	tokenEnv := fs.String("token-env", mcpInstallTokenEnvDefault, "name of the environment variable that holds the token")
	name := fs.String("name", "levelrail", "server name in the client config")
	write := fs.Bool("write", false, "merge the entry into the client's config file")
	yes := fs.Bool("yes", false, "with --write, do not ask first")
	force := fs.Bool("force", false, "with --write, replace an existing entry of the same name")
	jsonOut := fs.Bool("json", false, "print the result as JSON; never prompts, needs --yes to write")
	rest := args
	var client string
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		client, rest = rest[0], rest[1:]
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
	known := false
	for _, n := range mcpInstallClientNames {
		known = known || n == client
	}
	if !known || fs.NArg() > 0 {
		return fail(fmt.Sprintf("unknown or missing client %q, choose one of: %s", client, strings.Join(mcpInstallClientNames, ", ")))
	}
	if !envNameRE.MatchString(*tokenEnv) {
		return fail("--token-env must be a variable name such as " + mcpInstallTokenEnvDefault)
	}
	if strings.TrimSpace(*name) == "" {
		return fail("--name must not be empty")
	}
	base := resolveAPIURL(*urlFlag, lookupEnv, prog, resolveProfile("", lookupEnv))
	url := strings.TrimRight(base, "/") + "/mcp"
	res := mcpInstallResult{Client: client, URL: url, TokenEnv: *tokenEnv}

	if client == "claude-code" {
		res.Command = fmt.Sprintf("claude mcp add --transport http %s %s --header %s", mcpShellQuote(*name), mcpShellQuote(url), mcpShellQuote("Authorization: Bearer ${"+*tokenEnv+"}"))
		res.Snippet = res.Command + "\n"
		res.Notes = []string{
			"Run the command in a shell. It is single quoted so your shell keeps ${" + *tokenEnv + "} as text instead of expanding it now.",
			"Export " + *tokenEnv + " in the environment Claude Code starts from. Claude Code stores this entry itself, so --write does not apply.",
		}
		if *write {
			return fail("claude-code has no config file for this command to merge into: run the printed command instead")
		}
		return mcpInstallPrint(res, stdout, stderr, *jsonOut)
	}

	home, _ := userDirs(lookupEnv)
	if home == "" {
		return fail("cannot find your home directory")
	}
	key, entry, notes := mcpInstallEntry(client, url, *tokenEnv)
	path := mcpInstallPath(mcpInstallGOOS, client, home, lookupEnv)
	res.ConfigPath, res.Notes = path, notes
	snippet, err := json.MarshalIndent(map[string]any{key: map[string]any{*name: entry}}, "", "  ")
	if err != nil {
		return fail(err.Error())
	}
	res.Snippet = string(snippet) + "\n"
	if !*write {
		return mcpInstallPrint(res, stdout, stderr, *jsonOut)
	}

	roots := []string{home}
	if mcpInstallGOOS == "windows" {
		if v, ok := lookupEnv("APPDATA"); ok && v != "" {
			roots = append(roots, v)
		}
	}
	resolved, err := mcpInstallResolve(path, roots)
	if err != nil {
		return fail(err.Error())
	}
	var old []byte
	mode := os.FileMode(0o600)
	if st, err := os.Stat(resolved); err == nil {
		if !st.Mode().IsRegular() {
			return fail(resolved + " is not a regular file")
		}
		mode = st.Mode().Perm()
		if old, err = os.ReadFile(resolved); err != nil { //nolint:gosec // resolved per-client config location
			return fail(err.Error())
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fail(err.Error())
	}
	next, err := mcpInstallMerge(string(old), key, *name, entry, *force)
	if err != nil {
		return fail(err.Error())
	}
	diff := agentinit.Diff(string(old), next)
	res.Changed, res.DiffSummary = diff != "", diffSummary(diff)
	if !res.Changed {
		return mcpInstallPrint(res, stdout, stderr, *jsonOut)
	}
	if !*jsonOut {
		_, _ = fmt.Fprintf(stdout, "%s\n%s", path, diff)
	}
	if !*yes {
		if *jsonOut {
			return fail("--json does not prompt: pass --yes to write")
		}
		f, isFile := stdinSource.(*os.File)
		if ciMode || !isFile || !term.IsTerminal(int(f.Fd())) { //nolint:gosec // a terminal file descriptor always fits an int
			_, _ = fmt.Fprintln(stderr, "not a terminal: pass --yes to write")
			return exitUsage
		}
		_, _ = fmt.Fprint(stderr, "Write this change? [y/N] ")
		line, _ := bufio.NewReader(stdinSource).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			_, _ = fmt.Fprintln(stderr, "cancelled")
			return exitUsage
		}
	}
	if len(old) > 0 {
		if res.BackupPath, err = mcpInstallBackup(resolved, old); err != nil {
			return fail("could not back up the existing file, nothing was written: " + err.Error())
		}
	}
	if err := mcpInstallAtomicWrite(resolved, []byte(next), mode); err != nil {
		return fail(err.Error())
	}
	res.Written = true
	if !*jsonOut && res.BackupPath != "" {
		_, _ = fmt.Fprintf(stderr, "Backup saved to %s\n", res.BackupPath)
	}
	return mcpInstallPrint(res, stdout, stderr, *jsonOut)
}

func mcpInstallPrint(res mcpInstallResult, stdout, stderr io.Writer, jsonOut bool) int {
	if jsonOut {
		return mcpWriteJSON(stdout, stderr, res)
	}
	if res.Written {
		_, _ = fmt.Fprintf(stdout, "Wrote %s\n", res.ConfigPath)
	} else if res.ConfigPath != "" {
		_, _ = fmt.Fprintf(stdout, "# %s (dry run, nothing written, add --write to merge it)\n", res.ConfigPath)
	}
	if !res.Written {
		_, _ = fmt.Fprint(stdout, res.Snippet)
	}
	for _, n := range res.Notes {
		_, _ = fmt.Fprintf(stderr, "note: %s\n", n)
	}
	return exitOK
}
