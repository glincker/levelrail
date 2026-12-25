package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAppsGitSourceHealth(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: f4d1c53644b5
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps git-source health", "print the health report as JSON to stdout and nothing else", stderr)
	var app string
	fs.StringVar(&app, "app", "", "only the repository this app is connected to")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps git-source health [flags]\n\nLists apps whose repository or branch cannot be used, grouped by repository and cause.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, jsonOut, of, exitCode, ok := parseListClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr, lookupEnv)
	if !ok {
		return exitCode
	}
	health, err := client.GitSourceHealth(context.Background(), app)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read git source health: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, health, func() { printGitSourceHealth(stdout, prog, health) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printGitSourceHealth(w io.Writer, prog string, health apiclient.GitSourceHealth) {
	if len(health.Groups) == 0 && len(health.Stacks) == 0 {
		_, _ = fmt.Fprintln(w, "Every git source can read its repository.")
		return
	}
	for _, g := range health.Groups {
		names := make([]string, len(g.Apps))
		for i, a := range g.Apps {
			names[i] = a.Name
		}
		_, _ = fmt.Fprintf(w, "%s: %s (%s)\n", g.Repo, gitCauseText(g.Cause, g.Branch), strings.Join(names, ", "))
		if g.HiddenApps > 0 {
			_, _ = fmt.Fprintf(w, "  and %d app(s) you cannot see\n", g.HiddenApps)
		}
		switch {
		case g.SuggestedURL != "":
			guess := ""
			if g.SuggestionSource == "same_name" {
				guess = "  (same name in a connected account, check it is yours)"
			}
			_, _ = fmt.Fprintf(w, "  fix: %s apps git-source repoint --from %s --to %s%s\n", prog, g.RepoURL, g.SuggestedURL, guess)
		case g.SuggestedBranch != "":
			_, _ = fmt.Fprintf(w, "  fix: %s apps git-source repoint --from %s --to %s --branch %s=%s\n", prog, g.RepoURL, g.RepoURL, g.Branch, g.SuggestedBranch)
		}
	}
	for _, s := range health.Stacks {
		_, _ = fmt.Fprintf(w, "stack %s: %s on branch %s (%s)\n", s.Name, s.RepoURL, s.Branch, s.Code)
	}
}

func gitCauseText(cause, branch string) string {
	switch cause {
	case "repo_not_found":
		return "the repository is gone or the login cannot see it"
	case "branch_missing":
		return "branch " + branch + " does not exist"
	case "login_refused":
		return "the git host refused the login, reconnect or replace the token"
	case "webhook_missing":
		return "the push webhook is not registered"
	case "repo_moved":
		return "the repository has a new address"
	}
	return "the git host cannot be reached"
}

func runAppsGitSourceRepoint(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps git-source repoint", "print the plan or result as JSON to stdout and nothing else", stderr)
	var req apiclient.GitSourceRepointRequest
	var apps, confirm string
	var yes, dryRun bool
	branches := map[string]string{}
	fs.StringVar(&req.From, "from", "", "current repository URL (required)")
	fs.StringVar(&req.To, "to", "", "new repository URL, the same as --from to change only branches (required)")
	fs.Func("branch", "old=new branch name, repeatable", func(v string) error {
		old, next, ok := strings.Cut(v, "=")
		if !ok || old == "" || next == "" {
			return fmt.Errorf("want old=new, got %q", v)
		}
		branches[old] = next
		return nil
	})
	fs.StringVar(&req.ConnectionID, "connection", "", "git connection to use on the new host")
	fs.StringVar(&apps, "apps", "", "comma separated app names (default: every app on --from)")
	fs.StringVar(&confirm, "confirm-unproven", "", "comma separated apps to move although their last deployed commit was not found there")
	fs.BoolVar(&yes, "yes", false, "apply the plan")
	fs.BoolVar(&dryRun, "dry-run", false, "only print the plan")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps git-source repoint --from URL --to URL [--branch old=new] [--yes]\n\nPoints apps at a moved repository or renamed branch. Without --yes it only prints the plan. It never deploys.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, jsonOut, of, exitCode, ok := parseListClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr, lookupEnv)
	if !ok {
		return exitCode
	}
	if req.From == "" || req.To == "" {
		_, _ = fmt.Fprintf(stderr, "%s: apps git-source repoint needs --from and --to\n", prog)
		return exitUsage
	}
	req.BranchMap, req.Apps, req.ConfirmUnproven = branches, splitNonEmpty(apps), splitNonEmpty(confirm)
	req.DryRun = true
	res, err := client.RepointGitSources(context.Background(), req)
	if err == nil && yes && !dryRun && len(res.Rows) > 0 {
		// The apply is bound to the plan just read, so a change in between is refused.
		req.DryRun, req.PlanHash = false, res.PlanHash
		res, err = client.RepointGitSources(context.Background(), req)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("repoint git sources: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() { printGitSourceRepoint(stdout, prog, res) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	moved := false
	for _, r := range res.Rows {
		if r.Status == "failed" {
			return exitAPIError
		}
		moved = moved || r.Status == "repointed"
	}
	if yes && !dryRun && !moved {
		_, _ = fmt.Fprintf(stderr, "%s: no app was moved\n", prog)
		return exitAPIError
	}
	return exitOK
}

func gitCommitText(state string) string {
	switch state {
	case "found":
		return "the last deployed commit exists there"
	case "missing":
		return "the last deployed commit does not exist there"
	case "never_deployed":
		return "never deployed from git"
	}
	return "the last deployed commit could not be checked"
}

func gitCredentialText(kind string) string {
	switch kind {
	case "deploy_token":
		return "the app's saved token"
	case "git_connection":
		return "the connected account"
	case "github_app":
		return "the GitHub App"
	case "ssh_key":
		return "the app's SSH key"
	}
	return "none, public access"
}

func printGitSourceRepoint(w io.Writer, prog string, res apiclient.GitSourceRepointResult) {
	if len(res.Rows) == 0 {
		_, _ = fmt.Fprintln(w, "No app you can see uses the --from repository.")
	}
	for _, r := range res.Rows {
		_, _ = fmt.Fprintf(w, "%s: %s (%s) -> %s (%s)\n", r.App, r.OldRepoURL, r.OldBranch, r.NewRepoURL, r.NewBranch)
		if r.Credential != "" {
			_, _ = fmt.Fprintf(w, "  credential: %s\n", gitCredentialText(r.Credential))
		}
		if r.Blocked == "" {
			_, _ = fmt.Fprintf(w, "  commit: %s\n", gitCommitText(r.CommitState))
		}
		switch {
		case r.Status != "":
			_, _ = fmt.Fprintf(w, "  %s %s\n", r.Status, r.Detail+r.Blocked)
			if r.Webhook == "failed" {
				_, _ = fmt.Fprintf(w, "  webhook not registered, run: %s apps git-source register-webhook %s\n", prog, r.App)
			}
			if r.Status == "repointed" {
				_, _ = fmt.Fprintf(w, "  deploy when ready: %s apps git-source deploy %s\n", prog, r.App)
			}
		case r.Blocked != "":
			_, _ = fmt.Fprintf(w, "  skipped: %s\n", r.Blocked)
		case r.NeedsConfirm:
			_, _ = fmt.Fprintf(w, "  needs confirmation: --confirm-unproven %s\n", r.App)
		}
	}
	if res.HiddenApps > 0 {
		_, _ = fmt.Fprintf(w, "%d app(s) you cannot see also use this repository.\n", res.HiddenApps)
	}
	if res.DryRun && len(res.Rows) > 0 {
		_, _ = fmt.Fprintln(w, "Nothing changed. Add --yes to apply.")
	}
}
