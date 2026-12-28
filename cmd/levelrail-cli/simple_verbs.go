package main

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
)

// launchURL is a variable so tests never start a real browser.
var launchURL = openBrowser

// browsableURL picks the first address a browser can open: a wildcard has no page of its own,
// and only http(s) may reach the system opener because the value comes from the server.
func browsableURL(urls []string) string {
	for _, u := range urls {
		p, err := url.Parse(u)
		if err == nil && (p.Scheme == "http" || p.Scheme == "https") && p.Host != "" && !strings.Contains(p.Host, "*") {
			return u
		}
	}
	return ""
}

// runOpen implements "open <app>": print the app's public addresses, primary first, and open that one from a terminal.
func runOpen(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, "open", "print the addresses as JSON to stdout and nothing else", stderr)
	printOnly := fs.Bool("print", false, "print the addresses without opening a browser")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, openUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "open", "app name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	app, err := client.GetApp(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get app %q: %w", name, err))
	}
	urls := appPublicURLs(app, domainURLBuilder(context.Background(), client))
	if len(urls) == 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("app %q has no public address yet; add one with \"%s apps domains add %s DOMAIN\"", name, prog, name))
	}
	return writeResult(stdout, stderr, of, urls, func() {
		_, _ = fmt.Fprintln(stdout, strings.Join(urls, "\n"))
		// Pipes and CI only want the text.
		if target := browsableURL(urls); target != "" && !*printOnly && !ciMode && stdoutIsTerminal(stdout) {
			if err := launchURL(context.Background(), target); err == nil {
				_, _ = fmt.Fprintf(stderr, "opening %s\n", target)
			}
		}
	})
}

func openUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s open <app> [--print] [flags]
  %[1]s apps open <app> [--print] [flags]

Prints the app's public addresses, custom domains first, then the automatic URL.
On a terminal the first one also opens in your browser. Piped output, --json and
--print only print, and LEVELRAIL_NO_BROWSER=1 turns the browser off for good.

Examples:
  %[1]s open web
  %[1]s open web --print

Flags:
  --print             print the addresses without opening a browser
  --token string      API token (default: %[2]s env var, then the credentials file)
  --api-url string    control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string    named credentials profile to read (overrides APP_PROFILE, default "default")
  --json              print the addresses as JSON to stdout, nothing else
  --output string     output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string      JMESPath expression to filter the result before printing
  -h, --help          show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// runLogin is "auth login" at the top level.
func runLogin(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runAuthLogin(prog, args, stdout, stderr, lookupEnv, os.Stdin)
}

// runBackupAlias is "backup <db>", the same call as "backups trigger <db>".
func runBackupAlias(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runBackupsTrigger(prog, args, stdout, stderr, lookupEnv)
}

// runRestoreAlias is "restore <db>", the same call as "backups restore <db>".
func runRestoreAlias(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runBackupsRestore(prog, args, stdout, stderr, lookupEnv, os.Stdin)
}

// simpleVerbHelp is "arguments   summary" per short-help verb; the three spaces split the two.
var simpleVerbHelp = map[string]string{
	"up":       "up [dir] [--with postgres]   deploy this directory: app, databases, domain",
	"deploy":   "deploy [dir] | <app>   build a directory, or ship an image or commit",
	"rollback": "rollback <app>   go back to the last good deploy",
	"logs":     "logs <app>   recent logs",
	"restart":  "restart <app> [--wait]   recreate the app's container",
	"env":      "env set|unset|pull|push <app>   environment variables",
	"domains":  "domains list   domains and their routing",
	"db":       "db create|list|get   managed databases",
	"backup":   "backup <db>   back a database up now",
	"restore":  "restore <db> --latest --confirm <db>   restore the newest backup",
	"apps":     "apps list|get|create|scale   every app command",
	"status":   "status [<app> | --apps]   health of the server or an app",
	"open":     "open <app> [--print]   open in the browser, print URLs",
	"login":    "login [--device]   sign in and save a token",
}

// simpleGroups orders the short help by what a person is doing.
var simpleGroups = []struct {
	title string
	verbs []string
}{
	{"Start", []string{"login", "up", "open"}},
	{"Ship", []string{"deploy", "rollback", "restart", "apps"}},
	{"Watch", []string{"status", "logs"}},
	{"Configure", []string{"env", "domains"}},
	{"Data", []string{"db", "backup", "restore"}},
}

// simpleUsage is the short help: the everyday verbs only.
func simpleUsage(prog string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: deploy and run apps on your servers.\n\nUsage:\n  %s <command> [flags]\n", prog, prog)
	for _, g := range simpleGroups {
		fmt.Fprintf(&b, "\n%s:\n", g.title)
		for _, v := range g.verbs {
			args, desc, _ := strings.Cut(simpleVerbHelp[v], "   ")
			fmt.Fprintf(&b, "  %s %-30s %s\n", prog, args, desc)
		}
	}
	fmt.Fprintf(&b, `
More:
  %[1]s <command> -h          flags of one command
  %[1]s help topics           commands by area (help <topic>)
  %[1]s help <words...>       search the commands
  %[1]s help advanced         every command
  %[1]s commands --json       the same, for agents and completion
`, prog)
	return b.String()
}
