package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// gitReplaceApp is what the new token can do for one app of the connection.
type gitReplaceApp struct {
	App           string `json:"app"`
	OK            bool   `json:"ok"`
	Problem       string `json:"problem,omitempty"`
	DeployStarted bool   `json:"deploy_started"`
}

type gitReplaceReport struct {
	Connection apiclient.GitProviderConnectionResource `json:"connection"`
	Apps       []gitReplaceApp                         `json:"apps"`
}

func gitReplaceTokenUsage(prog string) string {
	// ref: ae56f54a5517
	return fmt.Sprintf(`Usage:
  %[1]s git-providers replace-token <id> --token-file PATH|- [--redeploy APP]... [--yes] [flags]

Saves a new access token on a connection that was made with a token. The id and
every app source stay the same. The server checks the token first and refuses
one of another account, so the old token stays in place on any refusal.
Afterwards every app that uses the connection is checked with the new token.

The token is read from a file, or from stdin with "-" (a pipe needs --yes).
It is never taken as an argument. Find the id with "%[1]s git-providers connections".

Examples:
  %[1]s git-providers replace-token gc_1 --token-file ./token.txt
  %[1]s git-providers replace-token gc_1 --token-file - --yes --redeploy web < token.txt

Flags:
`, prog)
}

func runGitProvidersReplaceToken(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	const label = "git-providers replace-token"
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	tokenFile := fs.String("token-file", "", "file holding the new access token, or - for stdin")
	yes := fs.Bool("yes", false, "replace without asking")
	var redeploy stringListFlag
	fs.Var(&redeploy, "redeploy", "start a deploy of this app once its access check passes (repeatable)")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, gitReplaceTokenUsage(prog))
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 1 || *tokenFile == "" {
		_, _ = fmt.Fprintf(stderr, "%s: %s requires <id> and --token-file\n\n", prog, label)
		fs.Usage()
		return exitUsage
	}
	id := fs.Arg(0)
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, err) }

	conns, err := client.ListGitConnections(ctx, "")
	if err != nil {
		return fail(fmt.Errorf("list git connections: %w", err))
	}
	i := slices.IndexFunc(conns, func(c apiclient.GitProviderConnectionResource) bool { return c.ID == id })
	if i < 0 {
		return fail(newValidationError("no git connection has the id %q; list them with %s git-providers connections", id, prog))
	}
	conn := conns[i]
	if conn.AuthMethod != "token" {
		return fail(newValidationError("%s was authorized in the browser and has no token to replace; press Re-authorize on it in the dashboard", conn.Label))
	}
	_, _ = fmt.Fprintf(stderr, "connection: %s (%s)\naccount:    %s on %s\nused by:    %d app(s)\n", conn.Label, conn.ID, conn.AccountName, conn.Host, conn.SourceCount)
	if err := confirmAction(os.Stdin, stderr, "Replace the stored token of "+conn.Label, *yes, "--yes"); err != nil {
		return fail(err)
	}
	token, err := readNewGitToken(*tokenFile, stderr)
	if err != nil {
		return fail(err)
	}
	res, err := client.ReplaceGitConnectionToken(ctx, id, token)
	if err != nil {
		return fail(fmt.Errorf("replace token: %w", err))
	}
	report := gitReplaceReport{Connection: res.GitProviderConnectionResource, Apps: checkGitReplaceApps(ctx, client, res.Sources, redeploy)}
	code := writeScheduledTaskResult(stdout, stderr, of, report, func() { printGitReplaceReport(stdout, report) })
	if code == exitOK && slices.ContainsFunc(report.Apps, func(a gitReplaceApp) bool { return a.Problem != "" }) {
		return exitCheckFailed
	}
	return code
}

// readNewGitToken reads one token; its errors never repeat what was read.
func readNewGitToken(path string, stderr io.Writer) (string, error) {
	var raw string
	var err error
	if path == "-" && stdinIsTerminal() {
		raw, err = promptHidden(stderr, "New access token: ")
	} else {
		raw, err = readSecretFileOrStdin(path)
	}
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(raw)
	if token == "" {
		return "", newValidationError("no token was given")
	}
	if len(strings.Fields(token)) != 1 {
		return "", newValidationError("the input must hold only the token, without spaces or extra lines")
	}
	return token, nil
}

// checkGitReplaceApps reads each app's branch with the credential a deploy would use, and deploys the named ones that pass.
func checkGitReplaceApps(ctx context.Context, client *Client, sources, redeploy []string) []gitReplaceApp {
	apps := make([]gitReplaceApp, 0, len(sources))
	for _, name := range sources {
		a := gitReplaceApp{App: name}
		access, err := client.ValidateGitSourceAccess(ctx, name)
		switch {
		case err != nil:
			a.Problem = "access check failed: " + err.Error()
		case !access.OK:
			a.Problem = "the repository could not be read"
			if access.Fix != nil {
				a.Problem = access.Fix.Hint
			}
		default:
			a.OK = true
		}
		if a.OK && slices.Contains(redeploy, name) {
			if dep, err := client.DeployGitSource(ctx, name, ""); err != nil {
				a.Problem = "deploy did not start: " + err.Error()
			} else {
				a.DeployStarted = dep.Started
			}
		}
		apps = append(apps, a)
	}
	for _, name := range redeploy {
		if !slices.Contains(sources, name) {
			apps = append(apps, gitReplaceApp{App: name, Problem: "not deployed: this app does not use the connection"})
		}
	}
	return apps
}

func printGitReplaceReport(out io.Writer, r gitReplaceReport) {
	_, _ = fmt.Fprintf(out, "token replaced on %s (%s)\n", r.Connection.Label, r.Connection.ID)
	for _, a := range r.Apps {
		state := "access ok"
		if a.Problem != "" {
			state = a.Problem
		}
		if a.DeployStarted {
			state += ", deploy started"
		}
		_, _ = fmt.Fprintf(out, "  %s: %s\n", a.App, state)
	}
}
