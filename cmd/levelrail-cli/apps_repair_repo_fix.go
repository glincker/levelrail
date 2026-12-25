package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/kit/untrusted"
)

// repoFixReasons explains an empty answer. An unknown reason is printed as it came.
var repoFixReasons = map[string]string{
	"not_failed":       "this deploy did not fail while building",
	"no_known_cause":   "the build failure has no known fix in the repository",
	"no_git_source":    "this app does not build from a git repository",
	"unsupported_host": "pull requests need an https repository on GitHub, GitLab, Gitea, Forgejo, Bitbucket Cloud or Azure DevOps",
	"not_github":       "this server opens pull requests for https GitHub repositories only",
	"no_connection":    "this app has no git connection that can open a pull request: connect the account, or store an access token that can write",
	"no_change_needed": "the branch needs no change, or the change cannot be made safely",
	"file_has_secret":  "the file looks like it contains a credential: remove it first",
}

// repoFixRequestName is what the git host calls the request. Servers before it was sent mean GitHub.
func repoFixRequestName(provider string) string {
	if provider == "gitlab" {
		return "merge request"
	}
	return "pull request"
}

// runRepoFix previews the repository change of a failed build, or opens the pull request for a reviewed one.
func runRepoFix(ctx context.Context, prog string, client *apiclient.Client, name string, f repairFlags, stdout, stderr io.Writer, jsonOut bool, of outputFlags) int {
	if f.openPR != "" {
		pr, err := client.OpenRepoFixPullRequest(ctx, name, f.deploy, f.openPR, f.digest)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("open pull request for %q: %w", name, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, pr, func() {
			_, _ = fmt.Fprintf(stdout, "%s #%d opened: %s\n", repoFixRequestName(pr.Provider), pr.PullRequest.Number, pr.PullRequest.URL)
			if pr.SwitchBuildType != "" {
				_, _ = fmt.Fprintf(stdout, "after merging, set the build method to %s\n", pr.SwitchBuildType)
			}
		})
	}
	p, err := client.PreviewRepoFix(ctx, name, f.deploy)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("repository fix for %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, p, func() {
		if len(p.Fixes) == 0 {
			why := repoFixReasons[p.Reason]
			if why == "" {
				why = p.Reason
			}
			_, _ = fmt.Fprintf(stdout, "no repository fix: %s\n", why)
		}
		for _, x := range p.Fixes {
			_, _ = fmt.Fprintf(stdout, "%s (%s in %s)\n", x.Title, x.Path, p.Repo)
			if x.ChangedSinceDeploy {
				_, _ = fmt.Fprintln(stdout, "the file changed after the failed deploy, this is its current version")
			}
			for _, l := range x.Diff {
				_, _ = fmt.Fprintf(stdout, "  %s %s\n", l.Op, untrusted.Clean(l.Text))
			}
			_, _ = fmt.Fprintf(stdout, "open: %s apps repair %s --open-pr %s --digest %s --deploy %s\n\n", prog, name, x.Code, x.Digest, p.DeployID)
		}
	})
}
