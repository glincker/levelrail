package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runDeploymentsFind answers "where is this commit live"; exit 1 when it is live nowhere.
func runDeploymentsFind(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 8d1b6929e1dd
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, "deployments find", "print the search result as JSON to stdout and nothing else", stderr)
	app := fs.String("app", "", "only this app")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s deploys find <sha|#pr|branch|message> [--app NAME] [--json]\n", prog)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.FindDeploys(context.Background(), fs.Arg(0), *app)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("find deploys: %w", err))
	}
	if code := writeScheduledTaskResult(stdout, stderr, of, res, func() { printDeployFind(stdout, res) }); code != exitOK {
		return code
	}
	for _, e := range res.Entries {
		if e.State == "live" {
			return exitOK
		}
	}
	return exitCheckFailed
}

func printDeployFind(out io.Writer, res apiclient.DeployFindResult) {
	_, _ = fmt.Fprintln(out, res.Summary)
	if len(res.Entries) == 0 {
		return
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "APP\tENV\tSTATE\tLIVE COMMIT\tPROMOTE TO")
	for _, e := range res.Entries {
		liveSHA := "-"
		if e.Live != nil {
			liveSHA = shortSHA(e.Live.CommitSHA)
		}
		targets := make([]string, 0, len(e.PromoteTo))
		for _, p := range e.PromoteTo {
			targets = append(targets, p.Environment+" ("+p.App+")")
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", e.App, dashIfEmpty(e.Environment), e.State, liveSHA, dashIfEmpty(strings.Join(targets, ", ")))
	}
	_ = tw.Flush()
}
