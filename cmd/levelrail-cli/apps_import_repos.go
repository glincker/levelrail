package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAppsImportRepos(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 697b43aad082
	var req apiclient.RepoBulkRequest
	failed := 0
	usage := func(p string) string {
		return fmt.Sprintf("Usage:\n  %s apps import-repos --repo <url#branch> [--repo ...] [--apply] [--deploy] [flags]\n\nPlans one app per repository. Nothing is created without --apply.\n%s", p, commonFlagsHelp)
	}
	code := runAPICmd(prog, apiCmd{label: "apps import-repos", usage: usage, args: 0,
		setup: func(fs *flag.FlagSet) {
			fs.Func("repo", "repository as url#branch, repeatable", func(v string) error {
				repoURL, branch, ok := strings.Cut(v, "#")
				if !ok || repoURL == "" || branch == "" {
					return fmt.Errorf("want url#branch")
				}
				req.Repos = append(req.Repos, apiclient.RepoBulkEntry{RepoURL: repoURL, Branch: branch})
				return nil
			})
			fs.StringVar(&req.ProjectID, "project", "", "project id for the new apps")
			fs.BoolVar(&req.Deploy, "deploy", false, "deploy each created app")
			req.DryRun = true
			fs.BoolFunc("apply", "create the apps instead of only planning", func(string) error { req.DryRun = false; return nil })
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			if len(req.Repos) == 0 {
				return nil, nil, newValidationError("--repo is required")
			}
			got, err := c.ImportRepos(ctx, req)
			if err != nil {
				return nil, nil, err
			}
			for _, res := range got.Results {
				if res.Status == "failed" {
					failed++
				}
			}
			return got, func(w io.Writer) {
				for _, res := range got.Results {
					_, _ = fmt.Fprintf(w, "%-12s %-32s %s@%s %s\n", res.Status, res.Name, res.RepoURL, res.Branch, res.Message)
				}
			}, nil
		}}, args, stdout, stderr, lookupEnv)
	if code == 0 && failed > 0 {
		return 1
	}
	return code
}
