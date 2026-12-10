package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const githubQuickPending = "pending"

func githubQuickUsage(prog string) string {
	// ref: f6a19d26e792
	return fmt.Sprintf(`Usage:
  %[1]s github-app quick status [flags]                 show whether it is offered and who is signed in
  %[1]s github-app quick start [--wait] [flags]         get a code to type on GitHub
  %[1]s github-app quick poll <flow-id> [flags]         check a started sign in once
  %[1]s github-app quick disconnect <connection-id>     forget a signed in account

Signs in to a shared GitHub App with a one-time code, so you do not have to
register an App of your own. It appears once git.github_shared_client_id is set.
`, prog)
}

func runGitHubAppQuick(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, githubQuickUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, githubQuickUsage(prog))
		return exitOK
	case "status":
		return runListCommand(prog, args[1:], stdout, stderr, lookupEnv, listCommandParams[apiclient.GitHubConnectStatus]{
			cmdLabel:  "github-app quick status",
			jsonUsage: "print the status as JSON to stdout and nothing else",
			usageText: fmt.Sprintf("Usage:\n  %s github-app quick status [flags]\n\nFlags:\n", prog),
			fetch: func(c *Client, ctx context.Context) (apiclient.GitHubConnectStatus, error) {
				return c.GetGitHubConnectStatus(ctx)
			},
			errVerb: "get github quick connect status",
			print:   printGitHubQuickStatus,
		})
	case "start":
		return runGitHubAppQuickStart(prog, args[1:], stdout, stderr, lookupEnv)
	case "poll":
		return runGitHubAppQuickPoll(prog, args[1:], stdout, stderr, lookupEnv)
	case "disconnect":
		return runGitProviders(prog, append([]string{"disconnect"}, args[1:]...), stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown github-app quick subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, githubQuickUsage(prog))
		return exitUsage
	}
}

func printGitHubQuickStatus(out io.Writer, s apiclient.GitHubConnectStatus) {
	_, _ = fmt.Fprintf(out, "available: %v\n", s.Available)
	if s.InstallURL != "" {
		_, _ = fmt.Fprintf(out, "install:   %s\n", s.InstallURL)
	}
	for _, c := range s.Connections {
		_, _ = fmt.Fprintf(out, "account:   %s (%s)\n", c.AccountName, c.ID)
	}
}

func runGitHubAppQuickStart(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "github-app quick start", "print the code (or with --wait the result) as JSON to stdout", stderr)
	wait := fs.Bool("wait", false, "wait until the code is entered on GitHub")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s github-app quick start [--wait] [flags]\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	start, err := client.StartGitHubConnect(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("start github sign in: %w", err))
	}
	if !*wait {
		return writeScheduledTaskResult(stdout, stderr, of, start, func() {
			_, _ = fmt.Fprintf(stdout, "open %s and enter %s\nthen run: %s github-app quick poll %s\n", start.VerificationURI, start.UserCode, prog, start.FlowID)
		})
	}
	// The prompt goes to stderr so --json leaves only the result on stdout.
	_, _ = fmt.Fprintf(stderr, "open %s and enter %s\n", start.VerificationURI, start.UserCode)
	interval := start.Interval
	for {
		time.Sleep(time.Duration(max(interval, 1)) * time.Second)
		res, err := client.PollGitHubConnect(ctx, start.FlowID)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("check github sign in: %w", err))
		}
		if res.Status == githubQuickPending {
			interval = res.Interval
			continue
		}
		return writeScheduledTaskResult(stdout, stderr, of, res, func() { printGitHubQuickPoll(stdout, res) })
	}
}

func runGitHubAppQuickPoll(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// Flags are parsed even without a flow id, so --json and --help still work.
	flowID, rest := "", args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		flowID, rest = args[0], args[1:]
	}
	return runListCommand(prog, rest, stdout, stderr, lookupEnv, listCommandParams[apiclient.GitHubConnectPoll]{
		cmdLabel:  "github-app quick poll",
		jsonUsage: "print the result as JSON to stdout and nothing else",
		usageText: fmt.Sprintf("Usage:\n  %s github-app quick poll <flow-id> [flags]\n\nFlags:\n", prog),
		fetch: func(c *Client, ctx context.Context) (apiclient.GitHubConnectPoll, error) {
			if flowID == "" {
				return apiclient.GitHubConnectPoll{}, errors.New("a flow id is required, see github-app quick start")
			}
			return c.PollGitHubConnect(ctx, flowID)
		},
		errVerb: "check github sign in",
		print:   printGitHubQuickPoll,
	})
}

func printGitHubQuickPoll(out io.Writer, r apiclient.GitHubConnectPoll) {
	_, _ = fmt.Fprintf(out, "status: %s\n", r.Status)
	if r.Connection != nil {
		_, _ = fmt.Fprintf(out, "account: %s (%s)\n", r.Connection.AccountName, r.Connection.ID)
	}
}
