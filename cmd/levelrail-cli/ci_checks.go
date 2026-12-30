package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

type migrationFinding struct {
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Line     int    `json:"line"`
	Message  string `json:"message"`
	Safer    string `json:"safer"`
}

type migrationLintResult struct {
	Dialect   string             `json:"dialect"`
	Findings  []migrationFinding `json:"findings"`
	Truncated bool               `json:"truncated"`
}

// postJSON sends body to one authenticated route and returns the response bytes.
func (c cliCall) postJSON(method, path string, body any) ([]byte, error) {
	// ref: 082f262c0c76
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return c.client.Raw(context.Background(), method, path, raw)
}

func lintMigrationUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s lint-migration <file|-> [--dialect postgres|mysql|sqlite] [flags]

Checks a SQL migration for statements that lock a big table or lose data and
suggests the safer form. Reads standard input for "-". Exits 1 when any
finding is reported, so a CI job can gate on it.
%[2]s`, prog, commonFlagsHelp)
}

// runLintMigration implements "lint-migration <file|->".
func runLintMigration(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var dialect string
	c, code, ok := parseCLICall(prog, "lint-migration", lintMigrationUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&dialect, "dialect", "", "postgres, mysql or sqlite (the server guesses when empty)")
	})
	if !ok {
		return code
	}
	if c.fs.NArg() != 1 {
		return c.invalid("lint-migration needs one SQL file, or - for standard input")
	}
	src, err := readInputFile(c.fs.Arg(0))
	if err != nil {
		return c.invalid("read migration: %v", err)
	}
	data, err := c.postJSON(http.MethodPost, "/api/v1/database-migrations/lint", map[string]string{"sql": src, "dialect": dialect})
	if err != nil {
		return c.fail(fmt.Errorf("lint migration: %w", err))
	}
	var res migrationLintResult
	if err := json.Unmarshal(data, &res); err != nil {
		return c.fail(fmt.Errorf("lint migration: unreadable response: %w", err))
	}
	if code := c.render(res, func() { printMigrationFindings(stdout, res) }); code != exitOK {
		return code
	}
	if len(res.Findings) > 0 {
		return exitCheckFailed
	}
	return exitOK
}

func readInputFile(path string) (string, error) {
	if path == "-" {
		b, err := io.ReadAll(os.Stdin)
		return string(b), err
	}
	b, err := os.ReadFile(path) //nolint:gosec // the operator names their own migration file
	return string(b), err
}

func printMigrationFindings(w io.Writer, res migrationLintResult) {
	if len(res.Findings) == 0 {
		_, _ = fmt.Fprintln(w, "no risky statements found")
		return
	}
	tw := tabwriter.NewWriter(termWriter(w), 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "LINE\tSEVERITY\tKIND\tPROBLEM\tSAFER")
	for _, f := range res.Findings {
		_, _ = fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", f.Line, f.Severity, f.Kind, asciiOnly(f.Message), asciiOnly(f.Safer))
	}
	_ = tw.Flush()
	if res.Truncated {
		_, _ = fmt.Fprintln(w, "more findings exist than the server returns")
	}
}

type newAppPreflight struct {
	Name        string   `json:"name,omitempty"`
	NodeID      string   `json:"node_id,omitempty"`
	Image       string   `json:"image,omitempty"`
	Port        int      `json:"port,omitempty"`
	Domains     []string `json:"domains,omitempty"`
	RequiredEnv []string `json:"required_env,omitempty"`
	GitURL      string   `json:"git_url,omitempty"`
	GitBranch   string   `json:"git_branch,omitempty"`
}

func preflightNewUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s preflight --image IMAGE [--name NAME] [--port N] [--domain A,B] [flags]
  %[1]s preflight --git URL [--branch main] [flags]

Runs the pre-deploy checks (DNS, ports, disk, image, env) for an app that does
not exist yet, so a CI job can fail before creating anything. Exits 1 on a fail.
Use "apps preflight <name>" for an app that already exists.

Flags:
  --image string      container image to check
  --git string        git repository to check instead of an image
  --branch string     git branch (default main when --git is set)
  --name string       app name
  --node string       node id to check against (default: the server decides)
  --port int          container port
  --domain string     comma separated domains
  --require-env string  comma separated env var names that must be set
%[2]s`, prog, commonFlagsHelp)
}

// runPreflightNew implements the top-level "preflight" for an app that is not created yet.
func runPreflightNew(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var req newAppPreflight
	var domains, requireEnv string
	c, code, ok := parseCLICall(prog, "preflight", preflightNewUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&req.Image, "image", "", "")
		fs.StringVar(&req.GitURL, "git", "", "")
		fs.StringVar(&req.GitBranch, "branch", "", "")
		fs.StringVar(&req.Name, "name", "", "")
		fs.StringVar(&req.NodeID, "node", "", "")
		fs.IntVar(&req.Port, "port", 0, "")
		fs.StringVar(&domains, "domain", "", "")
		fs.StringVar(&requireEnv, "require-env", "", "")
	})
	if !ok {
		return code
	}
	if req.Image == "" && req.GitURL == "" {
		return c.invalid("preflight needs --image or --git")
	}
	if req.GitURL != "" && req.GitBranch == "" {
		req.GitBranch = "main"
	}
	req.Domains, req.RequiredEnv = splitCSV(domains), splitCSV(requireEnv)
	data, err := c.postJSON(http.MethodPost, "/api/v1/preflight", req)
	if err != nil {
		return c.fail(fmt.Errorf("preflight: %w", err))
	}
	var report apiclient.PreflightReport
	if err := json.Unmarshal(data, &report); err != nil {
		return c.fail(fmt.Errorf("preflight: unreadable response: %w", err))
	}
	if code := c.render(report, func() { printPreflightHuman(stdout, report) }); code != exitOK {
		return code
	}
	if report.Status == "fail" {
		return preflightFailExit
	}
	return exitOK
}

func repoPreviewUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s repo-preview <repo-url> [--ref BRANCH] [flags]

Shows what Levelrail detects in a git repository (framework, build, ports)
before an app is created. A host that does not answer exits non-zero.
%[2]s`, prog, commonFlagsHelp)
}

// runRepoPreview implements "repo-preview <url>".
func runRepoPreview(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var ref string
	c, code, ok := parseCLICall(prog, "repo-preview", repoPreviewUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&ref, "ref", "", "branch, tag or commit (default: the repository default branch)")
	})
	if !ok {
		return code
	}
	if c.fs.NArg() != 1 {
		return c.invalid("repo-preview needs exactly one repository URL")
	}
	data, err := c.postJSON(http.MethodPost, "/api/v1/git-sources/preview", map[string]string{"repo_url": c.fs.Arg(0), "ref": ref})
	if err != nil {
		return c.fail(fmt.Errorf("repo preview: %w", err))
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return c.fail(fmt.Errorf("repo preview: unreadable response: %w", err))
	}
	return c.render(v, func() {
		var out bytes.Buffer
		if json.Indent(&out, bytes.TrimSpace(data), "", "  ") == nil {
			_, _ = fmt.Fprintln(stdout, out.String())
		}
	})
}

type projectScanPolicy struct {
	ProjectID string `json:"project_id"`
	Policy    string `json:"policy"`
	Gate      string `json:"gate"`
	Set       bool   `json:"set"`
}

func supplyChainPolicyUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s supply-chain policy get <project-id> [flags]
  %[1]s supply-chain policy set <project-id> off|warn|enforce|inherit [flags]

The scan policy applies to every app in the project; inherit clears the
override so apps follow the instance default.
%[2]s`, prog, commonFlagsHelp)
}

// runSupplyChainPolicy implements "supply-chain policy get|set".
func runSupplyChainPolicy(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || (args[0] != "get" && args[0] != "set") {
		_, _ = fmt.Fprint(stderr, supplyChainPolicyUsage(prog))
		return exitUsage
	}
	verb := args[0]
	c, code, ok := parseCLICall(prog, "supply-chain policy "+verb, supplyChainPolicyUsage(prog), args[1:], stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	want := 1
	if verb == "set" {
		want = 2
	}
	if c.fs.NArg() != want {
		return c.invalid("supply-chain policy %s needs %d argument(s), see --help", verb, want)
	}
	path := "/api/v1/projects/" + url.PathEscape(c.fs.Arg(0)) + "/supply-chain-policy"
	method, body := http.MethodGet, any(nil)
	if verb == "set" {
		val := c.fs.Arg(1)
		if val == "inherit" {
			val = ""
		} else if val != "off" && val != "warn" && val != "enforce" {
			return c.invalid("policy must be off, warn, enforce or inherit")
		}
		method, body = http.MethodPut, map[string]string{"policy": val}
	}
	var data []byte
	var err error
	if body == nil {
		data, err = c.client.Raw(context.Background(), method, path, nil)
	} else {
		data, err = c.postJSON(method, path, body)
	}
	if err != nil {
		return c.fail(fmt.Errorf("supply-chain policy %s: %w", verb, err))
	}
	var res projectScanPolicy
	if err := json.Unmarshal(data, &res); err != nil {
		return c.fail(fmt.Errorf("supply-chain policy %s: unreadable response: %w", verb, err))
	}
	return c.render(res, func() {
		if !res.Set {
			_, _ = fmt.Fprintf(stdout, "project %s follows the instance default\n", res.ProjectID)
			return
		}
		_, _ = fmt.Fprintf(stdout, "project %s: %s (gate %s)\n", res.ProjectID, res.Policy, res.Gate)
	})
}
