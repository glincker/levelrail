package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

type sourceDeployFlags struct {
	commit string
	latest bool
	branch string
	// fromCache rebuilds from the control plane's source cache only.
	fromCache bool
	// noCache rebuilds without the layer cache, this deploy only.
	noCache bool
	// dockerfile is "-" for stdin; dockerfileFile is a local path. Either one deploys without git.
	dockerfile     string
	dockerfileFile string
	contextFiles   stringListFlag
	// message says why, kept as the deploy's note.
	message string
}

// deployFromCache rebuilds the app from the control plane's source cache, the
// path that still works while the git host is down.
func deployFromCache(prog string, client *Client, name, commit string, extra deployExtraFlags, waiter *deployWaiter, stdout, stderr io.Writer, jsonOut bool, of outputFlags) int {
	result, err := client.DeployFromCache(context.Background(), name, apiclient.DeployFromCacheRequest{
		Commit: commit, OverrideFreeze: extra.overrideFreeze, OverrideReason: extra.overrideReason,
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("deploy app %q from cache: %w", name, err))
	}
	if result.WaitingForNode != nil {
		return reportNodeWait(prog, name, result.ID, *result.WaitingForNode, waiter != nil, stdout, stderr, of, result)
	}
	linked := linkedBuild{BuildTriggerResponse: result, WebURL: deployLink(client, name, result.ID)}
	return accepted(waiter, stdout, stderr, of, linked, result.ID, func() {
		defer printDashboardLink(stdout, linked.WebURL)
		_, _ = fmt.Fprintf(stdout, "deploying app %q from the source cache, deploy attempt %q (follow with \"%s apps deploys logs %s %s\")\n", name, result.ID, prog, name, result.ID)
	})
}

// deployFromSource builds the connected repository at a commit through the
// same endpoint the dashboard's deploy sheet uses.
func deployFromSource(prog string, client *Client, name string, f sourceDeployFlags, waiter *deployWaiter, stdout, stderr io.Writer, jsonOut bool, of outputFlags) int {
	ctx := context.Background()
	gs, err := client.GetGitSource(ctx, name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("load git source for app %q (connect one with \"apps git-source set\"): %w", name, err))
	}
	ref := f.commit
	if f.latest {
		cs, cerr := client.GitSourceCommits(ctx, name, f.branch, true)
		if cerr != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("resolve latest commit for app %q: %w", name, cerr))
		}
		if cs.Head == nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("resolve latest commit for app %q: branch %q has no commits", name, cs.Branch))
		}
		ref = cs.Head.SHA
	}
	req := buildTriggerRequest{
		RepoURL: gs.RepoURL,
		Ref:     ref,
		Build:   buildTriggerRequestBuild{Type: gs.BuildType, Path: gs.BuildPath, BaseDirectory: gs.BaseDirectory},
		NoCache: f.noCache,
		Message: f.message,
	}
	result, err := client.TriggerBuild(ctx, name, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("deploy app %q from commit %s: %w", name, shortSHA(ref), err))
	}
	printDeployWarning(stderr, result.Warning)
	if result.WaitingForNode != nil {
		return reportNodeWait(prog, name, result.ID, *result.WaitingForNode, waiter != nil, stdout, stderr, of, result)
	}
	linked := linkedBuild{BuildTriggerResponse: result, WebURL: deployLink(client, name, result.ID)}
	return accepted(waiter, stdout, stderr, of, linked, result.ID, func() {
		defer printDashboardLink(stdout, linked.WebURL)
		_, _ = fmt.Fprintf(stdout, "deploying %s of app %q, deploy attempt %q (follow with \"%s apps deploys logs %s %s\")\n", shortSHA(ref), name, result.ID, prog, name, result.ID)
	})
}

func runAppsGitSourceCommits(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps git-source commits", "print the commits response as JSON to stdout and nothing else", stderr)
	var branch string
	var refresh bool
	fs.StringVar(&branch, "branch", "", "branch to list (default: the connected branch)")
	fs.BoolVar(&refresh, "refresh", false, "bypass the short provider-side cache")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps git-source commits <name> [flags]\n\nLists the newest commits of the connected branch with what is deployed\nagainst them, plus suggested next steps.\n\nFlags:\n", prog))
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps git-source commits", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	cs, err := client.GitSourceCommits(context.Background(), name, branch, refresh)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list commits for app %q: %w", name, err))
	}
	return writeResult(stdout, stderr, of, cs, func() { printGitCommitsHuman(stdout, cs) })
}

func printGitCommitsHuman(out io.Writer, cs apiclient.GitSourceCommits) {
	state := "no deploy of this branch recorded"
	switch {
	case cs.UpToDate:
		state = "up to date"
	case cs.AheadBy != nil:
		state = fmt.Sprintf("%d commit(s) ahead of what is deployed", *cs.AheadBy)
	}
	_, _ = fmt.Fprintf(out, "branch: %s (%s)\nbuild:  %s\nstatus: %s\n\n", cs.Branch, cs.Provider, cs.Build.Summary, state)
	tw := tabwriter.NewWriter(termWriter(out), 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "SHA\tAGE\tAUTHOR\tDEPLOY\tMESSAGE")
	for _, c := range cs.Commits {
		age := "-"
		if !c.AuthoredAt.IsZero() {
			age = time.Since(c.AuthoredAt).Round(time.Minute).String()
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", shortSHA(c.SHA), age, orDash(c.Author), orDash(c.DeployStatus), orDash(c.Message))
	}
	_ = tw.Flush()
	for _, s := range cs.Suggestions {
		_, _ = fmt.Fprintf(out, "\n[%s] %s: %s\n", s.Severity, s.ID, s.Reason)
	}
}
